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
	"syscall"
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
	umamiReqTimeout        = 4 * time.Second
	umamiBatchTimeout      = 10 * time.Second
)

// ValidateUmamiConfig 校验 Umami Host 与 Website ID 格式，并阻断云元数据/link-local 网段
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
	if ip := net.ParseIP(u.Hostname()); isBlockedUmamiIP(ip) {
		return errors.New("Umami 服务地址不允许指向 link-local 或未指定地址")
	}
	return nil
}

func isBlockedUmamiIP(ip net.IP) bool {
	return ip != nil && (ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified())
}

func umamiDialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if isBlockedUmamiIP(net.ParseIP(host)) {
		return errors.New("Umami 服务地址不允许指向 link-local 或未指定地址")
	}
	return nil
}

var umamiDirectTransport = func() *http.Transport {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.Proxy = nil
	base.DialContext = (&net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   umamiDialControl,
	}).DialContext
	return base
}()

func newUmamiHTTPClient(proxyEnabled bool, proxyURL string, timeout time.Duration) *http.Client {
	client := newHTTPClient(proxyEnabled, proxyURL, timeout)
	if !proxyEnabled || strings.TrimSpace(proxyURL) == "" {
		client.Transport = umamiDirectTransport
	}
	// Umami /api/send 不应跟随重定向，防止通过 302 跳转至云元数据等受限地址
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return client
}

func shouldForwardUmamiEvent(evt *types.Event) bool {
	if evt == nil {
		return false
	}
	if evt.Status >= 400 {
		return false
	}
	switch evt.Action {
	case types.ActionProvide, types.ActionConfig:
		return false
	}
	if strings.EqualFold(evt.ClientType, "crawler") || strings.Contains(evt.UserAgent, "EcoHub-SSR") {
		return false
	}
	if isLoopbackHost(evt.Host) {
		return false
	}
	if evt.Action == types.ActionSearch && strings.Contains(evt.Resource, "没取到剧集列表") {
		return false
	}
	return true
}

func isLoopbackHost(raw string) bool {
	h := strings.TrimSpace(raw)
	if h == "" {
		return false
	}
	if host, _, err := net.SplitHostPort(h); err == nil && host != "" {
		h = host
	}
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// ForwardUmamiBatch 将采集队列中的一批事件富化并异步推送至 Umami /api/send
func ForwardUmamiBatch(cfg model.UmamiConfig, items []*types.Event) {
	if !cfg.Enabled || strings.TrimSpace(cfg.WebsiteId) == "" || len(items) == 0 {
		return
	}
	events := make([]types.Event, 0, len(items))
	for _, item := range items {
		if shouldForwardUmamiEvent(item) {
			events = append(events, *item)
		}
	}
	if len(events) == 0 {
		return
	}
	if db.Mdb != nil {
		enriched, err := enrich.EnrichLogEvents(events)
		if err != nil {
			syslog.Warnf("[Telemetry] Umami 事件元数据富化失败: %v", err)
		} else {
			events = enriched
		}
	}

	endpoint := normalizeUmamiHost(cfg.Host) + "/api/send"
	proxyEnabled, proxyURL, _ := repobase.ResolveUmamiProxy()
	client := newUmamiHTTPClient(proxyEnabled, proxyURL, umamiReqTimeout)
	batchCtx, batchCancel := context.WithTimeout(context.Background(), umamiBatchTimeout)
	defer batchCancel()
	sem := make(chan struct{}, umamiMaxConcurrency)
	var wg sync.WaitGroup
	var logOnce sync.Once

	for i := range events {
		if batchCtx.Err() != nil {
			syslog.Warnf("[Telemetry] Umami 批次超时，丢弃剩余 %d 条事件", len(events)-i)
			break
		}
		evt := events[i]
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(batchCtx, umamiReqTimeout)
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
	client := newUmamiHTTPClient(proxyEnabled, proxyURL, 8*time.Second)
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
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return formatUmamiUpstreamError(resp.StatusCode)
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
	if title := resolveUmamiTitle(action, evt); title != "" {
		payload["title"] = title
	}
	if distinctID := firstNonEmptyStr(evt.DeviceId, evt.UVMember); distinctID != "" {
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
		setOptionalStr(data, "resource_root_cat", evt.ResourceRootCat)
		setOptionalStr(data, "collect_source", evt.CollectSourceId)
		setOptionalStr(data, "play_source", firstNonEmptyStr(evt.CollectSourceName, evt.CollectSourceId))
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

func formatUmamiUpstreamError(status int) error {
	switch status {
	case http.StatusBadRequest:
		return fmt.Errorf("upstream status %d（请检查 Website ID 与请求参数）", status)
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("upstream status %d（认证或访问被拒绝）", status)
	case http.StatusNotFound:
		return fmt.Errorf("upstream status %d（请检查服务地址是否为 Umami 根地址）", status)
	case http.StatusTooManyRequests:
		return fmt.Errorf("upstream status %d（请求过于频繁）", status)
	default:
		return fmt.Errorf("upstream status %d", status)
	}
}

func resolveUmamiTitle(action string, evt *types.Event) string {
	switch action {
	case types.ActionPlay, types.ActionLive:
		return firstNonEmptyStr(evt.ResourceTitle, evt.PageTitle)
	case types.ActionClassify:
		return firstNonEmptyStr(evt.ResourceCat, evt.ResourceTitle, evt.PageTitle)
	case types.ActionSearch:
		return firstNonEmptyStr(evt.Resource, evt.PageTitle)
	default:
		return strings.TrimSpace(evt.PageTitle)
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
		return "Mozilla/5.0 (Linux; Android 12; TVBox; EcoHub) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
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
