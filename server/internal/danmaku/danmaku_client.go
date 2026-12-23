package danmaku

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"server/internal/model"
	"server/internal/repobase"
	"server/internal/utils"
)

func danmakuSniffBudget(cfg model.DanmakuConfig) time.Duration {
	if strings.TrimSpace(cfg.ApiURL) != "" {
		return 35 * time.Second
	}
	return 26 * time.Second
}

func danmakuSearchTimeout(cfg model.DanmakuConfig) time.Duration {
	if strings.TrimSpace(cfg.ApiURL) != "" {
		return 15 * time.Second
	}
	return 8 * time.Second
}

func danmakuCommentTimeout(cfg model.DanmakuConfig) time.Duration {
	if strings.TrimSpace(cfg.ApiURL) != "" {
		return 25 * time.Second
	}
	return 18 * time.Second
}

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

// doDandanplayGET 统一执行兼容弹弹play协议的 GET 请求（签名、代理、状态码与响应大小限制）
func doDandanplayGET(
	ctx context.Context,
	cfg model.DanmakuConfig,
	apiURL, apiPath string,
	timeout time.Duration,
	logPrefix string,
) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, &danmakuUpstreamError{reason: "弹幕接口地址无效"}
	}
	req.Header.Set("User-Agent", "EcoHub-Client/3.0")
	req.Header.Set("Accept", "application/json")
	signDandanplayRequest(req, cfg.AppID, cfg.AppSecret, apiPath)

	client, err := danmakuHTTPClient(timeout, apiURL)
	if err != nil {
		log.Printf("[Danmaku] 读取网络代理配置失败 err=%v", err)
		return nil, errProxyConfig
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[Danmaku] %s失败 err=%v", logPrefix, err)
		return nil, requestFailure(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("[Danmaku] %s状态码异常 status=%d", logPrefix, resp.StatusCode)
		return nil, statusFailure(resp.StatusCode, strings.TrimSpace(cfg.ApiURL) == "")
	}
	body, err := readLimitedDanmakuBody(resp.Body)
	if err != nil {
		return nil, requestFailure(err)
	}
	return body, nil
}

func loadDandanplayComments(ctx context.Context, cfg model.DanmakuConfig, baseURL string, episodeID int64) ([]model.DanmakuItem, error) {
	apiPath := fmt.Sprintf("/api/v2/comment/%d", episodeID)
	apiURL := fmt.Sprintf("%s/comment/%d?withRelated=true&chConvert=1", baseURL, episodeID)
	body, err := doDandanplayGET(ctx, cfg, apiURL, apiPath, danmakuCommentTimeout(cfg), fmt.Sprintf("请求弹幕详情 episodeID=%d", episodeID))
	if err != nil {
		return nil, err
	}

	var res struct {
		Comments []struct {
			P string `json:"p"` // "time,mode,color,user"
			M string `json:"m"` // 弹幕文字
		} `json:"comments"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, &danmakuUpstreamError{reason: "弹幕接口返回的内容无法解析"}
	}
	if len(res.Comments) == 0 {
		return nil, nil
	}

	items := make([]model.DanmakuItem, 0, len(res.Comments))
	for _, c := range res.Comments {
		if c.M == "" {
			continue
		}
		parts := strings.Split(c.P, ",")
		if len(parts) < 3 {
			continue
		}
		t, err := strconv.ParseFloat(parts[0], 64)
		if err != nil || t < 0 || t > 86400 {
			continue
		}
		modeVal, _ := strconv.Atoi(parts[1])
		colorInt, colorErr := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)

		mode := 0 // scroll
		if modeVal == 5 {
			mode = 1 // top
		} else if modeVal == 4 {
			mode = 2 // bottom
		}

		color := "#ffffff"
		if colorErr == nil && colorInt >= 0 && colorInt <= 0xffffff {
			color = fmt.Sprintf("#%06x", colorInt)
		}

		items = append(items, model.DanmakuItem{
			Text:  c.M,
			Time:  t,
			Color: color,
			Mode:  mode,
		})
	}
	return thinDanmaku(items), nil
}

// thinDanmaku 去掉同一时刻的重复句，再把仍挤在同一时刻的句子匀开。不限每秒条数。
func thinDanmaku(items []model.DanmakuItem) []model.DanmakuItem {
	const maxIn = 30000
	if len(items) > maxIn {
		items = items[:maxIn]
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Time < items[j].Time })
	seen := map[string]struct{}{}
	out := make([]model.DanmakuItem, 0, len(items))
	for _, it := range items {
		key := fmt.Sprintf("%d\n%s", int(it.Time*10), strings.TrimSpace(it.Text))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, it)
	}
	spreadSameMoment(out)
	return out
}

// spreadSameMoment 把同一时刻的句子摊到下一时刻之前，最多占满 1 秒。
// 弹幕源只给整秒时，不摊开就会在同一帧一起出发，屏上排成一竖条。
func spreadSameMoment(items []model.DanmakuItem) {
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && items[j].Time == items[i].Time {
			j++
		}
		if n := j - i; n > 1 {
			end := items[i].Time + 1
			if j < len(items) && items[j].Time < end {
				end = items[j].Time
			}
			span := end - items[i].Time
			for k := 1; k < n; k++ {
				items[i+k].Time += span * float64(k) / float64(n)
			}
		}
		i = j
	}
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
