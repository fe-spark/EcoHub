package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"server/internal/repobase"
	"server/internal/utils"
)

const liveDefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"

// resolveLiveProxyURL 当统一网络代理开启「电视直播」通道且目标非内网地址时返回代理地址
func resolveLiveProxyURL(targetURL string) string {
	if utils.IsPrivateOrLocalURL(targetURL) {
		return ""
	}
	ok, proxyURL, err := repobase.ResolveLiveProxy()
	if err != nil || !ok {
		return ""
	}
	return strings.TrimSpace(proxyURL)
}

func newLiveHTTPClient(timeout time.Duration, proxyURL string) *http.Client {
	return &http.Client{
		Transport: utils.GetOrCreateDirectOrProxyTransport(proxyURL),
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("重定向次数过多")
			}
			if req == nil || req.URL == nil || !utils.ValidURL(req.URL.String()) || utils.IsBlockedMetadataURL(req.URL.String()) {
				return errors.New("重定向目标地址无效")
			}
			if len(via) > 0 && via[0] != nil && via[0].URL != nil &&
				!isSameOriginURL(via[0].URL.String(), req.URL.String()) {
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
	bearerToken string,
) ([]byte, string, error) {
	return liveGETRead(ctx, rawURL, timeout, maxBytes, false, bearerToken)
}

func liveGETPrefixBytes(
	ctx context.Context,
	rawURL string,
	timeout time.Duration,
	maxBytes int64,
	bearerToken string,
) ([]byte, string, error) {
	return liveGETRead(ctx, rawURL, timeout, maxBytes, true, bearerToken)
}

func liveGETRead(
	ctx context.Context,
	rawURL string,
	timeout time.Duration,
	maxBytes int64,
	truncateOnLimit bool,
	bearerToken string,
) ([]byte, string, error) {
	if !utils.ValidURL(rawURL) || utils.IsBlockedMetadataURL(rawURL) {
		return nil, "", errors.New("请求地址无效")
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
	client := newLiveHTTPClient(timeout, proxyURL)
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
