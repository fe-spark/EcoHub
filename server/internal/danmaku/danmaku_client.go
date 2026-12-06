package danmaku

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"server/internal/model"
	"server/internal/repobase"
	"server/internal/utils"
)

func signDandanplayRequest(req *http.Request, appID, appSecret, apiPath string) {
	appID = strings.TrimSpace(appID)
	appSecret = strings.TrimSpace(appSecret)
	if appID == "" {
		return
	}
	req.Header.Set("X-AppId", appID)
	if appSecret != "" {
		timestamp := time.Now().Unix()
		toSign := fmt.Sprintf("%s%d%s%s", appID, timestamp, apiPath, appSecret)
		hash := sha256.Sum256([]byte(toSign))
		sig := base64.StdEncoding.EncodeToString(hash[:])

		req.Header.Set("X-Timestamp", strconv.FormatInt(timestamp, 10))
		req.Header.Set("X-Signature", sig)
	}
}

func resolveDanmuBaseURL(cfg model.DanmakuConfig) string {
	raw := strings.TrimSpace(cfg.ApiURL)
	if raw != "" {
		return strings.TrimRight(raw, "/")
	}
	return "https://api.dandanplay.net/api/v2"
}

// danmakuUpstreamError 带给人看的原因；原始错误只写日志，避免把接口地址或 token 回给前端
type danmakuUpstreamError struct {
	reason  string
	timeout bool
}

func (e *danmakuUpstreamError) Error() string { return e.reason }

func isDanmakuTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ue *danmakuUpstreamError
	return errors.As(err, &ue) && ue.timeout
}

// errProxyConfig 读不到后台「网络代理」配置时不发请求，避免绕过代理设置直连
var errProxyConfig = &danmakuUpstreamError{reason: "读取网络代理配置失败"}

func upstreamReason(err error) string {
	var ue *danmakuUpstreamError
	if errors.As(err, &ue) {
		return ue.reason
	}
	return "弹幕接口请求失败"
}

func requestFailure(err error) error {
	var netErr interface{ Timeout() bool }
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return &danmakuUpstreamError{reason: "弹幕接口请求超时", timeout: true}
	}
	return &danmakuUpstreamError{reason: "无法连接弹幕接口"}
}

func statusFailure(code int, official bool) error {
	switch {
	case (code == http.StatusUnauthorized || code == http.StatusForbidden) && official:
		return &danmakuUpstreamError{reason: fmt.Sprintf("弹弹play 鉴权失败（HTTP %d），请检查 AppId / AppSecret", code)}
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return &danmakuUpstreamError{reason: fmt.Sprintf("弹幕接口拒绝访问（HTTP %d），请检查接口地址里的 token", code)}
	default:
		return &danmakuUpstreamError{reason: fmt.Sprintf("弹幕接口返回 HTTP %d", code)}
	}
}

// danmakuHTTPClient 按后台「网络代理」的弹幕模块开关选择出口。
// 无代理时：目标已是内网或环回字面量才允许拨私网；主机名仍校验最终 IP，避免 DNS 重绑定。
func danmakuHTTPClient(timeout time.Duration, rawURL string) (*http.Client, error) {
	ok, proxyURL, err := repobase.ResolveDanmakuProxy()
	if err != nil {
		return nil, err
	}
	if !ok {
		proxyURL = ""
	}
	transport := utils.GetOrCreateProxyTransport("")
	if proxyURL != "" {
		transport = utils.GetOrCreateDirectOrProxyTransport(proxyURL)
	} else if danmakuHostAllowsPrivateDial(rawURL) {
		transport = utils.GetOrCreateDirectOrProxyTransport("")
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if req == nil || req.URL == nil || !utils.ValidURL(req.URL.String()) || danmakuHostBlocked(req.URL.Hostname()) {
				return errors.New("重定向目标地址无效")
			}
			return nil
		},
	}, nil
}

func danmakuHostAllowsPrivateDial(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return ip != nil && !utils.IsPublicOutboundIP(ip) && !danmakuHostBlocked(host)
}

func danmakuHostBlocked(host string) bool {
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return false
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

func truncateRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}
