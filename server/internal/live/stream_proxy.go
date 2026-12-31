package live

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"server/internal/infra/db"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
)

// 直播流反代：站点以 https 打开时，浏览器混合内容策略会拦截 http 直播流，
// 前端只能把这类线路标为「协议不支持」。这里仿台标反代的做法：仅对服务端
// 已登记的频道线路做同源反代，HLS 清单内的子清单/分片/密钥地址改写为带
// HMAC 签名的同源地址，避免变成开放代理。订阅（TVBox 等）接口不改写，仍输出原始地址。

const (
	maxStreamEntries       = 8192          // 白名单上限
	maxStreamPlaylistBytes = 2 << 20       // 单份 HLS 清单上限 2MB
	streamSignTTL          = 6 * time.Hour // 清单派生地址签名有效期
	streamFetchTimeout     = 20 * time.Second
)

type streamProxyEntry struct {
	targetURL string
	token     string
}

var (
	streamProxyMu      sync.RWMutex
	streamProxyEntries = make(map[string]streamProxyEntry)
	streamProxyLoaded  bool

	streamSignKeyOnce sync.Once
	streamSignKey     []byte
)

func computeStreamHash(rawURL string) string {
	sum := sha256.Sum256([]byte("live-stream\x00" + strings.TrimSpace(rawURL)))
	return hex.EncodeToString(sum[:8])
}

// shouldProxyStream 判断直播流是否需要反代：仅 http 流；云元数据始终拒绝；
// 内网 http 流仅与托管源同源时放行，避免外部源夹带跨源内网探测。
func shouldProxyStream(srcURI, streamURL string) bool {
	trimmed := strings.TrimSpace(streamURL)
	if !strings.HasPrefix(strings.ToLower(trimmed), "http://") || utils.IsBlockedMetadataURL(trimmed) {
		return false
	}
	if utils.IsPrivateOrLocalURL(trimmed) {
		return isSameOriginURL(srcURI, trimmed)
	}
	return true
}

func resetProxiedStreamsIfVersion(verBefore uint64, entries map[string]streamProxyEntry) bool {
	streamProxyMu.Lock()
	defer streamProxyMu.Unlock()
	if liveChannelsCache.version() != verBefore {
		return false
	}
	streamProxyEntries = entries
	streamProxyLoaded = true
	return true
}

func invalidateProxiedStreams() {
	streamProxyMu.Lock()
	streamProxyEntries = make(map[string]streamProxyEntry)
	streamProxyLoaded = false
	streamProxyMu.Unlock()
}

func lookupProxiedStream(hash string) (streamProxyEntry, bool, bool) {
	streamProxyMu.RLock()
	loaded := streamProxyLoaded
	entry, ok := streamProxyEntries[strings.TrimSpace(hash)]
	streamProxyMu.RUnlock()
	return entry, ok, loaded
}

// proxiedStreamPath 若该 http 线路已登记白名单，返回同源反代路径。
func proxiedStreamPath(rawURL string) (string, bool) {
	h := computeStreamHash(rawURL)
	if _, ok, _ := lookupProxiedStream(h); !ok {
		return "", false
	}
	return "/api/live/stream/" + h, true
}

func streamSigningKey() []byte {
	streamSignKeyOnce.Do(func() {
		streamSignKey = make([]byte, 32)
		if _, err := rand.Read(streamSignKey); err != nil {
			// 随机源不可用时退化为进程启动时间派生，签名仍不可由外部伪造猜测之外的问题
			sum := sha256.Sum256([]byte(strconv.FormatInt(time.Now().UnixNano(), 10)))
			streamSignKey = sum[:]
		}
	})
	return streamSignKey
}

func signStreamTarget(target string, exp int64) string {
	mac := hmac.New(sha256.New, streamSigningKey())
	mac.Write([]byte(target))
	mac.Write([]byte{0})
	mac.Write([]byte(strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// signedStreamSegmentPath 为清单派生地址（子清单/分片/密钥）生成带签名的同源路径。
func signedStreamSegmentPath(target string) string {
	exp := time.Now().Add(streamSignTTL).Unix()
	q := url.Values{}
	q.Set("u", base64.RawURLEncoding.EncodeToString([]byte(target)))
	q.Set("e", strconv.FormatInt(exp, 10))
	q.Set("s", signStreamTarget(target, exp))
	return "/api/live/stream-seg?" + q.Encode()
}

func verifySignedStreamTarget(uParam, eParam, sParam string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(uParam))
	if err != nil {
		return "", errors.New("参数无效")
	}
	target := string(raw)
	exp, err := strconv.ParseInt(strings.TrimSpace(eParam), 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", errors.New("签名已过期")
	}
	if !hmac.Equal([]byte(signStreamTarget(target, exp)), []byte(strings.TrimSpace(sParam))) {
		return "", errors.New("签名无效")
	}
	if !utils.ValidURL(target) || utils.IsBlockedMetadataURL(target) {
		return "", errors.New("目标地址无效")
	}
	return target, nil
}

var playlistURIAttrRe = regexp.MustCompile(`URI="([^"]*)"`)

// rewritePlaylistURIs 把 HLS 清单中的相对/绝对 URI 改写为签名同源地址。
// 派生地址若指向内网且与清单不同源则拒绝改写（保留原样，浏览器会自行拦截），
// 防止恶意清单借反代探测内网。
func rewritePlaylistURIs(playlist []byte, base *url.URL) []byte {
	wrap := func(ref string) string {
		ref = strings.TrimSpace(ref)
		if ref == "" || strings.HasPrefix(ref, "data:") {
			return ref
		}
		abs, err := base.Parse(ref)
		if err != nil || (abs.Scheme != "http" && abs.Scheme != "https") {
			return ref
		}
		target := abs.String()
		if utils.IsBlockedMetadataURL(target) {
			return ref
		}
		if utils.IsPrivateOrLocalURL(target) && !isSameOriginURL(base.String(), target) {
			return ref
		}
		return signedStreamSegmentPath(target)
	}

	lines := strings.Split(string(playlist), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			lines[i] = playlistURIAttrRe.ReplaceAllStringFunc(line, func(m string) string {
				sub := playlistURIAttrRe.FindStringSubmatch(m)
				return `URI="` + wrap(sub[1]) + `"`
			})
			continue
		}
		lines[i] = wrap(trimmed)
	}
	return []byte(strings.Join(lines, "\n"))
}

func isPlaylistResponse(target string, contentType string, head []byte) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "mpegurl") {
		return true
	}
	if IsLikelyM3U8(target) {
		return true
	}
	return strings.HasPrefix(strings.TrimSpace(string(head)), "#EXTM3U")
}

// fetchStreamUpstream 拉取上游流，返回响应与重定向后的最终地址（供清单相对 URI 解析）。
func fetchStreamUpstream(c *gin.Context, target, token string) (*http.Response, *url.URL, error) {
	if !utils.ValidURL(target) || utils.IsBlockedMetadataURL(target) {
		return nil, nil, errors.New("目标地址无效")
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	// cancel 在响应体读完后由调用方关闭 Body 时触发不便传递，这里靠超时与客户端断开回收
	_ = cancel
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", liveDefaultUserAgent)
	if tok := strings.TrimSpace(token); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if rng := c.GetHeader("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}

	client := newLiveHTTPClient(streamFetchTimeout, resolveLiveProxyURL(target))
	// 分片拉取不应被总超时截断：改用请求上下文控制，客户端 Timeout 仅约束建连到响应头阶段的近似
	client.Timeout = 0
	baseCheck := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if baseCheck != nil {
			if err := baseCheck(req, via); err != nil {
				return err
			}
		}
		// 重定向不得把反代带进内网（与初始目标同源除外）
		if len(via) > 0 && utils.IsPrivateOrLocalURL(req.URL.String()) &&
			!isSameOriginURL(via[0].URL.String(), req.URL.String()) {
			return errors.New("重定向目标地址无效")
		}
		return nil
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	finalURL := resp.Request.URL
	if finalURL == nil {
		finalURL, _ = url.Parse(target)
	}
	return resp, finalURL, nil
}

// serveStreamTarget 反代单个目标：HLS 清单改写 URI 后返回，其余内容透传。
func serveStreamTarget(c *gin.Context, target, token string) {
	resp, finalURL, err := fetchStreamUpstream(c, target, token)
	if err != nil {
		c.Status(http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		c.Status(resp.StatusCode)
		return
	}

	contentType := resp.Header.Get("Content-Type")
	// 先窥探头部判断是否清单；非清单则把已读部分与剩余流一起透传
	head := make([]byte, 512)
	n, _ := io.ReadFull(resp.Body, head)
	head = head[:n]

	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")

	if isPlaylistResponse(finalURL.String(), contentType, head) {
		rest, err := io.ReadAll(io.LimitReader(resp.Body, maxStreamPlaylistBytes))
		if err != nil {
			c.Status(http.StatusBadGateway)
			return
		}
		playlist := append(head, rest...)
		if len(playlist) > maxStreamPlaylistBytes {
			c.Status(http.StatusBadGateway)
			return
		}
		rewritten := rewritePlaylistURIs(playlist, finalURL)
		c.Data(http.StatusOK, "application/vnd.apple.mpegurl", rewritten)
		return
	}

	if contentType == "" {
		contentType = "application/octet-stream"
	}
	c.Header("Content-Type", contentType)
	if resp.ContentLength > 0 {
		c.Header("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		c.Header("Content-Range", cr)
	}
	c.Status(resp.StatusCode)
	_, _ = c.Writer.Write(head)
	_, _ = io.Copy(c.Writer, resp.Body)
}

// ServeProxiedStream 受控白名单直播流反代（https 页面播放 http 线路）
func (h *LiveHandler) ServeProxiedStream(c *gin.Context) {
	hash := strings.TrimSpace(c.Param("hash"))
	entry, ok, loaded := lookupProxiedStream(hash)
	if !ok && !loaded && db.Mdb != nil {
		_, _, _ = liveSfGroup.Do("rehydrate-streams", func() (any, error) {
			verBefore := liveChannelsCache.version()
			_, err := buildPublicChannelsFromDB(verBefore)
			return nil, err
		})
		entry, ok, _ = lookupProxiedStream(hash)
	}
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	serveStreamTarget(c, entry.targetURL, entry.token)
}

// ServeProxiedStreamSegment 清单派生地址反代（HMAC 签名校验，防开放代理）
func (h *LiveHandler) ServeProxiedStreamSegment(c *gin.Context) {
	target, err := verifySignedStreamTarget(c.Query("u"), c.Query("e"), c.Query("s"))
	if err != nil {
		c.Status(http.StatusForbidden)
		return
	}
	// 签名只证明地址来自本服务改写的清单；内网目标仍须与签名来源无关地拦截跨源探测，
	// 改写阶段已保证内网派生地址与清单同源，此处再挡元数据与明显私网字面量之外的风险由签名承担。
	if utils.IsBlockedMetadataURL(target) {
		c.Status(http.StatusForbidden)
		return
	}
	serveStreamTarget(c, target, "")
}
