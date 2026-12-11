package telemetry

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"server/internal/analytics/config"
	"server/internal/infra/syslog"
	"server/internal/model"
	"server/internal/repobase"

	"github.com/gin-gonic/gin"
)

const (
	sentryQueueSize         = 256
	slowRequestThreshold    = 3 * time.Second
	sentrySDKName           = "ecohub.go.telemetry"
	sentrySDKVersion        = "1.0.0"
)

// ParsedSentryDSN 解析后的 Sentry Store 上报端点参数
type ParsedSentryDSN struct {
	StoreURL  string
	PublicKey string
	ProjectID string
}

type sentryJob struct {
	cfg     model.SentryConfig
	payload map[string]any
}

var (
	sentryMu      sync.Mutex
	sentryCh      chan sentryJob
	sentryDone    chan struct{}
	sentryStarted atomic.Bool
)

// ParseSentryDSN 校验并解析 Sentry DSN 为 Store API 写入地址
func ParseSentryDSN(raw string) (*ParsedSentryDSN, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("Sentry DSN 不能为空")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("Sentry DSN 格式无效")
	}
	key := ""
	if u.User != nil {
		key = strings.TrimSpace(u.User.Username())
	}
	if key == "" {
		return nil, errors.New("Sentry DSN 缺少 Public Key")
	}
	trimmedPath := strings.Trim(u.Path, "/")
	if trimmedPath == "" {
		return nil, errors.New("Sentry DSN 缺少 Project ID")
	}
	parts := strings.Split(trimmedPath, "/")
	projectID := parts[len(parts)-1]
	if projectID == "" {
		return nil, errors.New("Sentry DSN 缺少 Project ID")
	}
	prefix := ""
	if len(parts) > 1 {
		prefix = "/" + strings.Join(parts[:len(parts)-1], "/")
	}
	storeURL := fmt.Sprintf("%s://%s%s/api/%s/store/", u.Scheme, u.Host, prefix, projectID)
	return &ParsedSentryDSN{
		StoreURL:  storeURL,
		PublicKey: key,
		ProjectID: projectID,
	}, nil
}

// StartSentryWorker 启动非阻塞 Sentry 上报工作协程（幂等）
func StartSentryWorker() {
	if !sentryStarted.CompareAndSwap(false, true) {
		return
	}
	ch := make(chan sentryJob, sentryQueueSize)
	done := make(chan struct{})
	sentryMu.Lock()
	sentryCh = ch
	sentryDone = done
	sentryMu.Unlock()
	go func() {
		defer close(done)
		for job := range ch {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			if err := dispatchSentryEvent(ctx, job.cfg, job.payload); err != nil {
				syslog.Warnf("[Telemetry] Sentry 上报失败: %v", err)
			}
			cancel()
		}
	}()
}

// StopSentryWorker 排空并停止 Sentry 上报工作协程
func StopSentryWorker(timeout time.Duration) {
	sentryMu.Lock()
	ch := sentryCh
	done := sentryDone
	sentryCh = nil
	sentryDone = nil
	sentryMu.Unlock()
	sentryStarted.Store(false)
	if ch == nil {
		return
	}
	close(ch)
	if done == nil {
		return
	}
	if timeout <= 0 {
		<-done
		return
	}
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

// CaptureServerError 异步上报服务端异常/5xx 错误至 Sentry
func CaptureServerError(method, path string, status int, elapsed time.Duration, msg, stack string) {
	cfg := config.CurrentConfig().Sentry
	if !cfg.Enabled || cfg.DSN == "" {
		return
	}
	payload := buildSentryEventPayload(cfg.Environment, "error", msg, map[string]any{
		"http.method": method,
		"http.status": fmt.Sprintf("%d", status),
		"platform":    "server",
	}, map[string]any{
		"method":     method,
		"path":       path,
		"status":     status,
		"latency_ms": elapsed.Milliseconds(),
		"stack":      stack,
	})
	enqueueSentry(cfg, payload)
}

// CaptureSlowRequest 按采样率上报超时慢请求（跳过 SSE 长连接与媒体分片代理）
func CaptureSlowRequest(method, path string, status int, elapsed time.Duration) {
	if elapsed < slowRequestThreshold || shouldIgnoreSlowPath(path) {
		return
	}
	cfg := config.CurrentConfig().Sentry
	if !cfg.Enabled || cfg.DSN == "" || cfg.TracesSampleRate <= 0 {
		return
	}
	if cfg.TracesSampleRate < 1 && rand.Float64() > cfg.TracesSampleRate {
		return
	}
	msg := fmt.Sprintf("Slow HTTP %s %s (%dms)", method, path, elapsed.Milliseconds())
	payload := buildSentryEventPayload(cfg.Environment, "warning", msg, map[string]any{
		"http.method": method,
		"http.status": fmt.Sprintf("%d", status),
		"platform":    "server",
		"kind":        "slow_request",
	}, map[string]any{
		"method":     method,
		"path":       path,
		"status":     status,
		"latency_ms": elapsed.Milliseconds(),
	})
	enqueueSentry(cfg, payload)
}

// GinPanicRecovery 替换默认 gin.Recovery 的崩溃拦截器，同时上报 Sentry 并响应 500
func GinPanicRecovery(c *gin.Context, recovered any) {
	stack := string(debug.Stack())
	errMsg := fmt.Sprintf("panic: %v", recovered)
	syslog.Errorf("[HTTP] Panic recovered %s %s: %s\n%s", c.Request.Method, c.Request.URL.Path, errMsg, stack)
	CaptureServerError(c.Request.Method, c.Request.URL.Path, http.StatusInternalServerError, 0, errMsg, stack)
	c.AbortWithStatus(http.StatusInternalServerError)
}

// SendSentryTest 同步发送一条测试事件验证 Sentry 连通性
func SendSentryTest(cfg model.SentryConfig) error {
	if _, err := ParseSentryDSN(cfg.DSN); err != nil {
		return err
	}
	env := strings.TrimSpace(cfg.Environment)
	if env == "" {
		env = "production"
	}
	payload := buildSentryEventPayload(env, "info", "EcoHub Sentry test event", map[string]any{
		"platform": "server",
		"source":   "manage_test",
	}, map[string]any{
		"tested_at": time.Now().UTC().Format(time.RFC3339),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return dispatchSentryEvent(ctx, cfg, payload)
}

func enqueueSentry(cfg model.SentryConfig, payload map[string]any) {
	if !sentryStarted.Load() {
		StartSentryWorker()
	}
	sentryMu.Lock()
	ch := sentryCh
	sentryMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- sentryJob{cfg: cfg, payload: payload}:
	default:
	}
}

func dispatchSentryEvent(ctx context.Context, cfg model.SentryConfig, payload map[string]any) error {
	parsed, err := ParseSentryDSN(cfg.DSN)
	if err != nil {
		return err
	}
	authHeader := fmt.Sprintf(
		"Sentry sentry_version=7, sentry_client=%s/%s, sentry_key=%s",
		sentrySDKName,
		sentrySDKVersion,
		parsed.PublicKey,
	)
	proxyEnabled, proxyURL, _ := repobase.ResolveSentryProxy()
	return postJSON(ctx, proxyEnabled, proxyURL, 8*time.Second, parsed.StoreURL, map[string]string{
		"X-Sentry-Auth": authHeader,
	}, payload)
}

func buildSentryEventPayload(
	environment string,
	level string,
	message string,
	tags map[string]any,
	extra map[string]any,
) map[string]any {
	return map[string]any{
		"event_id":    newHexEventID(),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"platform":    "go",
		"level":       level,
		"environment": environment,
		"message":     message,
		"tags":        tags,
		"extra":       extra,
		"sdk": map[string]string{
			"name":    sentrySDKName,
			"version": sentrySDKVersion,
		},
	}
}

func newHexEventID() string {
	var b [16]byte
	_, _ = cryptorand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func shouldIgnoreSlowPath(path string) bool {
	return strings.Contains(path, "/stream") ||
		strings.Contains(path, "/progress-stream") ||
		strings.HasPrefix(path, "/api/film/proxy") ||
		strings.HasPrefix(path, "/api/hls/")
}
