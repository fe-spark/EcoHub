package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"server/internal/repobase"
	"server/internal/utils"
)

const liveDefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"

// isBlockedMetadataIP 始终拦截链路本地/云元数据、组播与未指定地址
func isBlockedMetadataIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

// isBlockedMetadataHost 始终拦截链路本地/云元数据、组播与未指定地址字面量及常见云元数据主机名
func isBlockedMetadataHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "metadata.google.internal" {
		return true
	}
	return isBlockedMetadataIP(net.ParseIP(h))
}

var lookupLiveIPAddrs = net.DefaultResolver.LookupIPAddr

// isSafeProxyTargetURL 经代理发请求时先校验域名解析结果，防止代理拨号绕过直连 DialControl 访问元数据或内网
func isSafeProxyTargetURL(ctx context.Context, raw string, allowPrivate bool) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := u.Hostname()
	if isBlockedMetadataHost(host) {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return allowPrivate || utils.IsPublicOutboundIP(ip)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ips, err := lookupLiveIPAddrs(ctx, host)
	if err != nil || len(ips) == 0 {
		return allowPrivate
	}
	for _, item := range ips {
		if isBlockedMetadataIP(item.IP) {
			return false
		}
		if !allowPrivate && !utils.IsPublicOutboundIP(item.IP) {
			return false
		}
	}
	return true
}

var livePrivateDirectTransport = &http.Transport{
	DialContext:           dialPrivateExceptMetadata,
	MaxIdleConns:          100,
	MaxIdleConnsPerHost:   20,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
}

func dialPrivateExceptMetadata(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedMetadataIP(ip) {
			return nil, errors.New("禁止访问云元数据或链路本地地址")
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	var allowed []net.IP
	for _, item := range ips {
		if isBlockedMetadataIP(item.IP) {
			return nil, errors.New("目标域名解析到受限元数据或链路本地地址")
		}
		allowed = append(allowed, item.IP)
	}
	if len(allowed) == 0 {
		return nil, errors.New("无法解析目标主机地址")
	}
	var lastErr error
	for _, ip := range allowed {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

// isValidLiveTargetURL 校验目标 URL 是否为合法 http/https 且未命中元数据地址
func isValidLiveTargetURL(raw string, allowPrivate bool) bool {
	trimmed := strings.TrimSpace(raw)
	if !utils.ValidURL(trimmed) {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" {
		return false
	}
	if isBlockedMetadataHost(u.Hostname()) {
		return false
	}
	if allowPrivate {
		return true
	}
	if isPrivateOrLocalURL(trimmed) {
		return false
	}
	return utils.IsSafeOutboundURL(trimmed)
}

// isPrivateOrLocalURL 判断 URL 是否指向私网/环回/容器内网地址
func isPrivateOrLocalURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return !utils.IsPublicOutboundIP(ip)
	}
	// 无点号的单段主机名（如 Docker Compose 服务名 iptv-api）视为内网地址
	return !strings.Contains(host, ".")
}

// resolveLiveProxyURL 当统一网络代理开启「电视直播」通道且目标非内网地址时返回代理地址
func resolveLiveProxyURL(targetURL string) string {
	if isPrivateOrLocalURL(targetURL) {
		return ""
	}
	ok, proxyURL, err := repobase.ResolveLiveProxy()
	if err != nil || !ok {
		return ""
	}
	return strings.TrimSpace(proxyURL)
}

func newLiveHTTPClient(timeout time.Duration, proxyURL string, allowPrivate bool) *http.Client {
	var transport *http.Transport
	switch {
	case proxyURL != "":
		transport = utils.GetOrCreateDirectOrProxyTransport(proxyURL)
	case allowPrivate:
		transport = livePrivateDirectTransport
	default:
		transport = utils.GetOrCreateProxyTransport("")
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("重定向次数过多")
			}
			if req == nil || req.URL == nil {
				return errors.New("重定向目标地址不安全")
			}
			sameOrigin := len(via) > 0 && via[0] != nil && via[0].URL != nil &&
				isSameOriginURL(via[0].URL.String(), req.URL.String())
			// 仅当首跳本身为内网地址且重定向目标与其同源时才放行内网访问，防止公网源 302 穿透内网 SSRF
			allowRedirectPrivate := allowPrivate && sameOrigin && isPrivateOrLocalURL(via[0].URL.String())
			if !isValidLiveTargetURL(req.URL.String(), allowRedirectPrivate) {
				return errors.New("重定向目标地址不安全")
			}
			if proxyURL != "" && !isSafeProxyTargetURL(req.Context(), req.URL.String(), allowRedirectPrivate) {
				return errors.New("重定向目标地址不安全")
			}
			if len(via) > 0 && via[0] != nil && via[0].URL != nil && !sameOrigin {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}

func liveGETBytes(
	ctx context.Context,
	rawURL string,
	timeout time.Duration,
	maxBytes int64,
	allowPrivate bool,
	bearerToken string,
) ([]byte, string, error) {
	return liveGETRead(ctx, rawURL, timeout, maxBytes, false, allowPrivate, bearerToken)
}

func liveGETPrefixBytes(
	ctx context.Context,
	rawURL string,
	timeout time.Duration,
	maxBytes int64,
	allowPrivate bool,
	bearerToken string,
) ([]byte, string, error) {
	return liveGETRead(ctx, rawURL, timeout, maxBytes, true, allowPrivate, bearerToken)
}

func liveGETRead(
	ctx context.Context,
	rawURL string,
	timeout time.Duration,
	maxBytes int64,
	truncateOnLimit bool,
	allowPrivate bool,
	bearerToken string,
) ([]byte, string, error) {
	if !isValidLiveTargetURL(rawURL, allowPrivate) {
		return nil, "", errors.New("请求地址无效或不允许访问")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, strings.TrimSpace(rawURL), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", liveDefaultUserAgent)
	if tok := strings.TrimSpace(bearerToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	proxyURL := resolveLiveProxyURL(rawURL)
	if proxyURL != "" && !isSafeProxyTargetURL(reqCtx, rawURL, allowPrivate) {
		return nil, "", errors.New("请求地址无效或不允许访问")
	}
	client := newLiveHTTPClient(timeout, proxyURL, allowPrivate)
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil {
			return nil, "", fmt.Errorf("请求失败: %w", ue.Err)
		}
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("上游返回 HTTP %d", resp.StatusCode)
	}
	readLimit := maxBytes
	if !truncateOnLimit {
		readLimit = maxBytes + 1
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, readLimit))
	if err != nil {
		return nil, "", err
	}
	if !truncateOnLimit && int64(len(data)) > maxBytes {
		return nil, "", errors.New("响应超过大小限制")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// isSameOriginURL 判断两个 URL 是否同源（协议、主机与规范端口一致）
func isSameOriginURL(a, b string) bool {
	ua, err1 := url.Parse(strings.TrimSpace(a))
	ub, err2 := url.Parse(strings.TrimSpace(b))
	if err1 != nil || err2 != nil || ua.Scheme == "" || ub.Scheme == "" {
		return false
	}
	if !strings.EqualFold(ua.Scheme, ub.Scheme) || !strings.EqualFold(ua.Hostname(), ub.Hostname()) {
		return false
	}
	portOf := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if strings.EqualFold(u.Scheme, "https") {
			return "443"
		}
		return "80"
	}
	return portOf(ua) == portOf(ub)
}

// tokenForSameOrigin 仅当目标 URL 与服务基准地址同源时才附带 Bearer Token，避免凭据跨源泄露
func tokenForSameOrigin(baseURL, targetURL, token string) string {
	if strings.TrimSpace(token) == "" || !isSameOriginURL(baseURL, targetURL) {
		return ""
	}
	return token
}
