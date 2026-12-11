package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"server/internal/analytics/enrich"
	"server/internal/analytics/types"
	"server/internal/infra/db"
	"server/internal/infra/syslog"
	"server/internal/model"
	"server/internal/repobase"
)

const (
	defaultUmamiFallbackUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	umamiMaxConcurrency    = 4
)

// ValidateUmamiConfig 校验 Umami Host 与 Website ID 格式
func ValidateUmamiConfig(cfg model.UmamiConfig) error {
	if strings.TrimSpace(cfg.WebsiteId) == "" {
		return errors.New("启用 Umami 时 Website ID 不能为空")
	}
	host := strings.TrimRight(strings.TrimSpace(cfg.Host), "/")
	if host == "" {
		return errors.New("Umami 服务地址不能为空")
	}
	u, err := url.Parse(host)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("Umami 服务地址格式无效，请输入有效的 http:// 或 https:// 地址")
	}
	return nil
}

// ForwardUmamiBatch 将采集队列中的一批事件富化并异步推送至 Umami /api/send
func ForwardUmamiBatch(cfg model.UmamiConfig, items []*types.Event) {
	if !cfg.Enabled || strings.TrimSpace(cfg.WebsiteId) == "" || len(items) == 0 {
		return
	}
	events := make([]types.Event, 0, len(items))
	for _, item := range items {
		if item != nil {
			events = append(events, *item)
		}
	}
	if len(events) == 0 {
		return
	}
	if db.Mdb != nil {
		if enriched, err := enrich.EnrichLogEvents(events); err == nil {
			events = enriched
		}
	}

	endpoint := normalizeUmamiHost(cfg.Host) + "/api/send"
	proxyEnabled, proxyURL, _ := repobase.ResolveUmamiProxy()
	client := newHTTPClient(proxyEnabled, proxyURL, 8*time.Second)
	sem := make(chan struct{}, umamiMaxConcurrency)
	var wg sync.WaitGroup
	var logOnce sync.Once

	for i := range events {
		evt := events[i]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if err := sendUmamiEvent(ctx, client, endpoint, cfg.WebsiteId, &evt); err != nil {
				logOnce.Do(func() {
					syslog.Warnf("[Telemetry] Umami 上报失败: %v", err)
				})
			}
		}()
	}
	wg.Wait()
}

// SendUmamiTest 同步发送一条测试事件验证 Umami 连通性与 Website ID
func SendUmamiTest(cfg model.UmamiConfig) error {
	if err := ValidateUmamiConfig(cfg); err != nil {
		return err
	}
	endpoint := normalizeUmamiHost(cfg.Host) + "/api/send"
	proxyEnabled, proxyURL, _ := repobase.ResolveUmamiProxy()
	client := newHTTPClient(proxyEnabled, proxyURL, 8*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return sendUmamiEvent(ctx, client, endpoint, cfg.WebsiteId, &types.Event{
		Action:     "test",
		ClientType: "server",
		Path:       "/",
		PageTitle:  "EcoHub Umami Test",
		Method:     http.MethodGet,
		Status:     200,
	})
}

func sendUmamiEvent(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	websiteID string,
	evt *types.Event,
) error {
	raw, err := json.Marshal(buildUmamiPayload(websiteID, evt))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", resolveUmamiUserAgent(evt))

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(snippet))
		if msg == "" {
			return fmt.Errorf("upstream status %d", resp.StatusCode)
		}
		return fmt.Errorf("upstream status %d: %s", resp.StatusCode, msg)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return nil
}

func buildUmamiPayload(websiteID string, evt *types.Event) map[string]any {
	action := strings.TrimSpace(evt.Action)
	urlPath := firstNonEmptyStr(evt.Page, evt.Path, "/")
	if !strings.HasPrefix(urlPath, "/") {
		urlPath = "/" + urlPath
	}

	payload := map[string]any{
		"website":  strings.TrimSpace(websiteID),
		"hostname": normalizeHostname(evt.Host),
		"url":      urlPath,
	}
	if title := strings.TrimSpace(evt.PageTitle); title != "" {
		payload["title"] = title
	}
	if distinctID := firstNonEmptyStr(evt.DeviceId, evt.UVMember, evt.IPPreview); distinctID != "" {
		payload["id"] = distinctID
	}
	if screen := normalizeScreen(evt.Screen); screen != "" {
		payload["screen"] = screen
	}
	// 内网地址 Umami 会记成未知，也不应离开本机。
	if ip := publicClientIP(evt.ClientIP); ip != "" {
		payload["ip"] = ip
	}

	// 页面浏览记为标准 Pageview，交互行为（play/live/search/classify/provide/config/test）记为自定义事件
	if action != "" && action != types.ActionBrowse {
		payload["name"] = "ecohub_" + action
		data := map[string]any{
			"source":     firstNonEmptyStr(evt.ClientType, "server"),
			"status":     evt.Status,
			"latency_ms": evt.LatencyMs,
		}
		setOptionalStr(data, "resource", evt.Resource)
		setOptionalStr(data, "resource_title", evt.ResourceTitle)
		setOptionalStr(data, "resource_cat", evt.ResourceCat)
		setOptionalStr(data, "query", evt.Query)
		setOptionalStr(data, "app_version", evt.AppVersion)
		setOptionalStr(data, "device_model", evt.DeviceModel)
		setOptionalStr(data, "os", evt.OS)
		payload["data"] = data
	}

	return map[string]any{
		"type":    "event",
		"payload": payload,
	}
}

func resolveUmamiUserAgent(evt *types.Event) string {
	ua := strings.TrimSpace(evt.UserAgent)
	if strings.Contains(ua, "Mozilla/") {
		return ua
	}
	switch strings.ToLower(strings.TrimSpace(evt.ClientType)) {
	case "android":
		return "Mozilla/5.0 (Linux; Android 14; EcoHub) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"
	case "harmony":
		return "Mozilla/5.0 (OpenHarmony; HarmonyOS; EcoHub) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"
	case "ios":
		return "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile EcoHub"
	case "tvbox":
		return "Mozilla/5.0 (Linux; TVBox; EcoHub) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	default:
		return defaultUmamiFallbackUA
	}
}

func normalizeScreen(raw string) string {
	w, h, ok := strings.Cut(strings.ToLower(strings.TrimSpace(raw)), "x")
	if !ok {
		return ""
	}
	wi, err1 := strconv.Atoi(w)
	hi, err2 := strconv.Atoi(h)
	if err1 != nil || err2 != nil || wi <= 0 || hi <= 0 || wi > 10000 || hi > 10000 {
		return ""
	}
	return strconv.Itoa(wi) + "x" + strconv.Itoa(hi)
}

func publicClientIP(raw string) string {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return ""
	}
	return ip.String()
}

func normalizeHostname(raw string) string {
	h := strings.TrimSpace(raw)
	if h == "" {
		return "ecohub"
	}
	if host, _, err := net.SplitHostPort(h); err == nil && host != "" {
		return host
	}
	return h
}

func normalizeUmamiHost(raw string) string {
	host := strings.TrimRight(strings.TrimSpace(raw), "/")
	if host == "" {
		return "https://cloud.umami.is"
	}
	return host
}

func setOptionalStr(props map[string]any, key, val string) {
	if trimmed := strings.TrimSpace(val); trimmed != "" {
		props[key] = trimmed
	}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
