package utils

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	xproxy "golang.org/x/net/proxy"
)

/*
网络请求, 数据爬取
*/

func newDirectTransport(control func(network, address string, c syscall.RawConn) error) *http.Transport {
	return &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
			Control:   control,
		}).DialContext,
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   30,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

// 共享 HTTP Transport，复用 TCP 长连接与 DNS 缓存，带拨号/握手超时与直连公网 IP 防护。
var sharedTransport = newDirectTransport(SafeOutboundDialControl)

// directTransport 共享直连 HTTP Transport（允许局域网与容器服务名，拦截云元数据/link-local/未指定/组播地址，不读取系统代理环境变量）。
var directTransport = newDirectTransport(allowPrivateExceptMetadataDialControl)

// 代理 Transport 缓存池 (proxyURL -> *http.Transport)，避免高并发下频繁建连
var (
	proxyTransportsMu sync.RWMutex
	proxyTransports   = map[string]*http.Transport{}
	proxyTransportGen atomic.Uint64
)

const maxProxyTransports = 16

// GetOrCreateProxyTransport 根据代理地址复用或创建长连接池。
// http/https 走 CONNECT；socks5/socks5h 走 SOCKS5 拨号。地址无效时请求失败，避免静默改回直连。
func GetOrCreateProxyTransport(proxyStr string) *http.Transport {
	t, _ := resolveProxyTransport(proxyStr, false)
	return t
}

// GetOrCreateDirectOrProxyTransport 与 GetOrCreateProxyTransport 相同，但无代理时直连允许访问内网地址。
func GetOrCreateDirectOrProxyTransport(proxyStr string) *http.Transport {
	t, _ := resolveProxyTransport(proxyStr, true)
	return t
}

// IsBlockedMetadataIP 始终拦截链路本地/云元数据、组播与未指定地址。
func IsBlockedMetadataIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

// IsBlockedMetadataHost 拦截常见云元数据主机名与链路本地/未指定/组播 IP 字面量。
func IsBlockedMetadataHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "metadata.google.internal" {
		return true
	}
	return IsBlockedMetadataIP(net.ParseIP(h))
}

// IsBlockedMetadataURL 判断 URL 主机是否为受限的云元数据/链路本地/未指定/组播地址。
func IsBlockedMetadataURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	return IsBlockedMetadataHost(u.Hostname())
}

// allowPrivateExceptMetadataDialControl 在直连拨号瞬间拦截链路本地/云元数据、未指定与组播 IP，放行常规私网与环回。
func allowPrivateExceptMetadataDialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errors.New("目标地址无效")
	}
	if IsBlockedMetadataHost(host) {
		return errors.New("拒绝连接受限元数据或链路本地地址")
	}
	return nil
}

// IsPrivateOrLocalURL 判断 URL 是否指向局域网、环回或容器内网服务名（供服务集成自动绕过代理直连）。
func IsPrivateOrLocalURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return !IsPublicOutboundIP(ip)
	}
	// 无点号的单段主机名（如 Docker Compose 服务名）视为内网地址
	return !strings.Contains(host, ".")
}

// NewEphemeralProxyTransport 创建独立的一次性代理 Transport（供连通性测试使用，不进入全局连接池）。
func NewEphemeralProxyTransport(proxyStr string) (*http.Transport, error) {
	proxyStr = normalizeProxyURL(proxyStr)
	if proxyStr == "" {
		return nil, fmt.Errorf("代理地址不能为空")
	}
	return newProxyTransport(proxyStr)
}

func redactProxyForErr(raw string) string {
	if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.Host != "" {
		u.User = nil
		return u.String()
	}
	if at := strings.LastIndex(raw, "@"); at >= 0 {
		return raw[at+1:]
	}
	return raw
}

func resolveProxyTransport(proxyStr string, allowPrivateDirect bool) (*http.Transport, bool) {
	proxyStr = normalizeProxyURL(proxyStr)
	if proxyStr == "" {
		if allowPrivateDirect {
			return directTransport, true
		}
		return sharedTransport, true
	}
	gen := proxyTransportGen.Load()
	proxyTransportsMu.RLock()
	if t, ok := proxyTransports[proxyStr]; ok {
		proxyTransportsMu.RUnlock()
		return t, true
	}
	proxyTransportsMu.RUnlock()

	t, err := newProxyTransport(proxyStr)
	if err != nil {
		log.Printf("创建代理传输失败: %v", err)
		return &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				return nil, err
			},
		}, false
	}

	proxyTransportsMu.Lock()
	defer proxyTransportsMu.Unlock()
	if proxyTransportGen.Load() != gen {
		// 创建期间发生过 ResetProxyTransports，避免把过期配置回写进连接池。
		t.CloseIdleConnections()
		return t, true
	}
	if existing, ok := proxyTransports[proxyStr]; ok {
		if t != existing {
			t.CloseIdleConnections()
		}
		return existing, true
	}
	if len(proxyTransports) >= maxProxyTransports {
		for k, old := range proxyTransports {
			old.CloseIdleConnections()
			delete(proxyTransports, k)
			break
		}
	}
	proxyTransports[proxyStr] = t
	return t, true
}

func normalizeProxyURL(proxyStr string) string {
	proxyStr = strings.TrimSpace(proxyStr)
	if proxyStr == "" {
		return ""
	}
	if !strings.Contains(proxyStr, "://") {
		proxyStr = "http://" + proxyStr
	}
	u, err := url.Parse(proxyStr)
	if err != nil || u.Host == "" {
		return proxyStr
	}
	u.Scheme = strings.ToLower(u.Scheme)
	return u.String()
}

func newProxyTransport(proxyStr string) (*http.Transport, error) {
	u, err := url.Parse(proxyStr)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("代理地址无效: %s", redactProxyForErr(proxyStr))
	}
	base := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		base.Proxy = http.ProxyURL(u)
		return base, nil
	case "socks5", "socks5h":
		var auth *xproxy.Auth
		if u.User != nil {
			pass, _ := u.User.Password()
			auth = &xproxy.Auth{User: u.User.Username(), Password: pass}
		}
		dialer, err := xproxy.SOCKS5("tcp", u.Host, auth, &net.Dialer{
			Timeout:   20 * time.Second,
			KeepAlive: 30 * time.Second,
		})
		if err != nil {
			return nil, fmt.Errorf("创建 SOCKS5 代理失败: %w", err)
		}
		if cd, ok := dialer.(xproxy.ContextDialer); ok {
			base.DialContext = cd.DialContext
		} else {
			base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				return dialer.Dial(network, addr)
			}
		}
		return base, nil
	default:
		return nil, fmt.Errorf("不支持的代理协议 %q", u.Scheme)
	}
}

// 共享单例 HTTP 客户端
var httpClient = &http.Client{
	Transport:     sharedTransport,
	Timeout:       20 * time.Second,
	CheckRedirect: CheckSafeOutboundRedirect,
}

// RequestInfo 请求参数结构体
type RequestInfo struct {
	Uri           string          `json:"uri"`                // 请求url地址
	Params        url.Values      `json:"param"`              // 请求参数
	Header        http.Header     `json:"header"`             // 请求头数据
	Resp          []byte          `json:"resp"`               // 响应结果数据
	Err           string          `json:"err"`                // 错误信息
	Ctx           context.Context `json:"-"`                  // 可选，停止采集时取消在途 HTTP
	ProxyURL      string          `json:"proxyUrl,omitempty"` // 可选，网络代理地址
	SkipTLSVerify bool            `json:"-"`                  // 仅自签名源站跳过证书校验
}

// userAgents 现代主流浏览器 UA 池（Chrome / Firefox / Edge）
var userAgents = []string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/121.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/121.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36 Edg/122.0.0.0",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/121.0.0.0 Safari/537.36 Edg/121.0.0.0",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:123.0) Gecko/20100101 Firefox/123.0",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:122.0) Gecko/20100101 Firefox/122.0",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 14.3; rv:123.0) Gecko/20100101 Firefox/123.0",
}

func randomUA() string {
	return userAgents[rand.Intn(len(userAgents))]
}

func setHTTPRequestHeaders(req *http.Request, customHeader http.Header) {
	req.Header.Set("User-Agent", randomUA())
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Connection", "keep-alive")
	req.Header.Set("Cache-Control", "no-cache")

	if customHeader != nil {
		for k, v := range customHeader {
			if strings.EqualFold(k, "timeout") {
				continue
			}
			for _, val := range v {
				req.Header.Add(k, val)
			}
		}
	}
}

// decompressBody 自动检测并解压 Gzip / Deflate 压缩数据
func decompressBody(resp *http.Response) ([]byte, error) {
	var reader io.Reader = resp.Body

	encoding := strings.ToLower(resp.Header.Get("Content-Encoding"))
	if encoding == "gzip" {
		gz, err := gzip.NewReader(io.LimitReader(resp.Body, maxOutboundResponseBytes+1))
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		reader = gz
	} else if encoding == "deflate" {
		flateReader := flate.NewReader(io.LimitReader(resp.Body, maxOutboundResponseBytes+1))
		defer flateReader.Close()
		reader = flateReader
	}

	body, err := readLimitedBytes(reader)
	if err != nil {
		return nil, err
	}

	// 魔法头双重校验：若未声明 Content-Encoding 但开头为 Gzip 标志位 \x1f\x8b，则强制解压
	if len(body) >= 2 && body[0] == 0x1f && body[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(body))
		if err == nil {
			decompressed, err := readLimitedBytes(gz)
			gz.Close()
			if err == nil {
				return decompressed, nil
			}
		}
	}

	return body, nil
}

const maxOutboundResponseBytes = 32 << 20

func readLimitedBytes(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxOutboundResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxOutboundResponseBytes {
		return nil, fmt.Errorf("response body exceeds %d bytes limit", maxOutboundResponseBytes)
	}
	return data, nil
}

var (
	sharedInsecureTransport   = insecureTransport(sharedTransport)
	proxyInsecureTransportsMu sync.RWMutex
	proxyInsecureTransports   = map[string]*http.Transport{}
)

func insecureTransport(base *http.Transport) *http.Transport {
	cloned := base.Clone()
	cloned.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	return cloned
}

func getOrCreateInsecureTransport(base *http.Transport, proxyURL string) *http.Transport {
	proxyURL = normalizeProxyURL(proxyURL)
	if proxyURL == "" {
		return sharedInsecureTransport
	}
	proxyInsecureTransportsMu.RLock()
	if t, ok := proxyInsecureTransports[proxyURL]; ok {
		proxyInsecureTransportsMu.RUnlock()
		return t
	}
	proxyInsecureTransportsMu.RUnlock()

	proxyInsecureTransportsMu.Lock()
	defer proxyInsecureTransportsMu.Unlock()
	if existing, ok := proxyInsecureTransports[proxyURL]; ok {
		return existing
	}
	if len(proxyInsecureTransports) >= maxProxyTransports {
		for k, old := range proxyInsecureTransports {
			old.CloseIdleConnections()
			delete(proxyInsecureTransports, k)
			break
		}
	}
	t := insecureTransport(base)
	proxyInsecureTransports[proxyURL] = t
	return t
}

// ResetProxyTransports 清理并关闭全部代理传输池（代理配置变更或重置时调用）。
func ResetProxyTransports() {
	proxyTransportGen.Add(1)
	sharedTransport.CloseIdleConnections()
	sharedInsecureTransport.CloseIdleConnections()

	var stale []*http.Transport
	proxyTransportsMu.Lock()
	for k, transport := range proxyTransports {
		if transport != nil {
			stale = append(stale, transport)
		}
		delete(proxyTransports, k)
	}
	proxyTransportsMu.Unlock()

	proxyInsecureTransportsMu.Lock()
	for k, transport := range proxyInsecureTransports {
		if transport != nil {
			stale = append(stale, transport)
		}
		delete(proxyInsecureTransports, k)
	}
	proxyInsecureTransportsMu.Unlock()

	for _, transport := range stale {
		transport.CloseIdleConnections()
	}
}

// ApiGet 高性能原生 HTTP GET 请求（自动解压 Gzip/Deflate）
func ApiGet(r *RequestInfo) {
	if r == nil {
		return
	}
	targetUrl := buildUrl(r.Uri, r.Params)
	ctx := context.Background()
	if r.Ctx != nil {
		ctx = r.Ctx
	}
	req, err := http.NewRequestWithContext(ctx, "GET", targetUrl, nil)
	if err != nil {
		r.Resp = nil
		r.Err = fmt.Sprintf("create request failed: %v, url=%s", err, targetUrl)
		return
	}

	setHTTPRequestHeaders(req, r.Header)

	transport := sharedTransport
	proxyValid := true
	if strings.TrimSpace(r.ProxyURL) != "" {
		transport, proxyValid = resolveProxyTransport(r.ProxyURL, false)
	}
	if r.SkipTLSVerify && proxyValid {
		transport = getOrCreateInsecureTransport(transport, r.ProxyURL)
	}

	timeout := 20 * time.Second
	if r.Header != nil {
		if t, _ := strconv.Atoi(r.Header.Get("timeout")); t > 0 {
			timeout = time.Duration(t) * time.Second
		}
	}

	var client *http.Client
	if transport == sharedTransport && timeout == 20*time.Second {
		client = httpClient
	} else {
		client = &http.Client{
			Transport:     transport,
			Timeout:       timeout,
			CheckRedirect: CheckSafeOutboundRedirect,
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		r.Resp = nil
		r.Err = fmt.Sprintf("%v, url=%s", err, targetUrl)
		return
	}
	defer resp.Body.Close()

	body, err := decompressBody(resp)
	if err != nil {
		r.Resp = nil
		r.Err = fmt.Sprintf("decompress/read response failed: %v, url=%s", err, targetUrl)
		return
	}

	if (resp.StatusCode == 200 || (resp.StatusCode >= 300 && resp.StatusCode <= 399)) && len(body) > 0 {
		r.Resp = body
		r.Err = ""
	} else {
		r.Resp = nil
		if resp.StatusCode == http.StatusTooManyRequests {
			if retryAfter := parseRetryAfterHeader(resp.Header.Get("Retry-After"), time.Now()); retryAfter > 0 {
				r.Err = fmt.Sprintf("Too Many Requests, status=%d, retry_after=%ds, url=%s", resp.StatusCode, int(retryAfter/time.Second), targetUrl)
			} else {
				r.Err = fmt.Sprintf("Too Many Requests, status=%d, url=%s", resp.StatusCode, targetUrl)
			}
		} else {
			r.Err = fmt.Sprintf("unexpected response status=%d, url=%s", resp.StatusCode, targetUrl)
		}
	}
}

// ApiTest 处理 API 测试请求
func ApiTest(r *RequestInfo) error {
	ApiGet(r)
	if r.Err != "" {
		log.Printf("ApiTest 访问失败: %s, Error: %s\n", buildUrl(r.Uri, r.Params), r.Err)
		return fmt.Errorf("%s", r.Err)
	}
	return nil
}

// buildUrl 安全拼接 URL 和 Query 参数
func buildUrl(base string, params url.Values) string {
	if len(params) == 0 {
		return base
	}
	u, err := url.Parse(base)
	if err != nil {
		if strings.Contains(base, "?") {
			return base + "&" + params.Encode()
		}
		return base + "?" + params.Encode()
	}
	q := u.Query()
	for k, v := range params {
		for _, val := range v {
			q.Set(k, val)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}
