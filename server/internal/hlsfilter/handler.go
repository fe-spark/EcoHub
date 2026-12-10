package hlsfilter

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"server/internal/utils"

	"github.com/gin-gonic/gin"
	"golang.org/x/sync/singleflight"
)

const (
	maxPlaylistBytes = 4 * 1024 * 1024
	cacheMaxEntries  = 512
	cacheTTL         = 10 * time.Minute
	fetchTimeout     = 10 * time.Second
	sfCleanTimeout   = 20 * time.Second
)

type cachedPlaylist struct {
	isMaster        bool
	cacheable       bool
	finalURL        string
	content         string
	removedCount    int
	removedDuration float64
	expiresAt       time.Time
}

// Service 提供 HLS 清单拉取、广告过滤与内存缓存能力。
type Service struct {
	client *http.Client
	sf     singleflight.Group

	mu    sync.Mutex
	cache map[string]cachedPlaylist
}

// NewDefaultService 创建复用服务端公网安全连接池的默认服务实例。
func NewDefaultService() *Service {
	client := &http.Client{
		Transport:     utils.GetOrCreateProxyTransport(""),
		Timeout:       fetchTimeout,
		CheckRedirect: utils.CheckSafeOutboundRedirect,
	}
	return NewService(client)
}

// NewService 使用指定 HTTP 客户端创建服务实例（便于单测注入）。
func NewService(client *http.Client) *Service {
	return &Service{
		client: client,
		cache:  make(map[string]cachedPlaylist),
	}
}

func (s *Service) getCached(key string) (cachedPlaylist, bool) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.cache[key]
	if !ok {
		return cachedPlaylist{}, false
	}
	if now.After(item.expiresAt) {
		delete(s.cache, key)
		return cachedPlaylist{}, false
	}
	return item, true
}

func (s *Service) setCached(key string, item cachedPlaylist) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cache) >= cacheMaxEntries {
		for k, v := range s.cache {
			if now.After(v.expiresAt) {
				delete(s.cache, k)
			}
		}
		if len(s.cache) >= cacheMaxEntries {
			for k := range s.cache {
				delete(s.cache, k)
				break
			}
		}
	}
	item.expiresAt = now.Add(cacheTTL)
	s.cache[key] = item
}

func (s *Service) fetchAndClean(ctx context.Context, targetURL string) (cachedPlaylist, error) {
	if cached, ok := s.getCached(targetURL); ok {
		return cached, nil
	}

	val, err, _ := s.sf.Do(targetURL, func() (any, error) {
		if cached, ok := s.getCached(targetURL); ok {
			return cached, nil
		}

		// 脱离首个调用方的取消信号，避免单个客户端断连连带中断合流请求
		sfCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sfCleanTimeout)
		defer cancel()

		req, err := http.NewRequestWithContext(sfCtx, http.MethodGet, targetURL, nil)
		if err != nil {
			return cachedPlaylist{}, err
		}
		req.Header.Set("User-Agent", "EcoHub-Server")
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Accept-Encoding", "identity")

		resp, err := s.client.Do(req)
		if err != nil {
			return cachedPlaylist{}, err
		}
		defer resp.Body.Close()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return cachedPlaylist{}, fmt.Errorf("upstream status %d", resp.StatusCode)
		}
		rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxPlaylistBytes+1))
		if err != nil {
			return cachedPlaylist{}, err
		}
		if len(rawBytes) > maxPlaylistBytes {
			return cachedPlaylist{}, fmt.Errorf("playlist exceeds %d bytes", maxPlaylistBytes)
		}
		text := string(rawBytes)
		if !strings.Contains(text, "#EXTM3U") {
			return cachedPlaylist{}, fmt.Errorf("not an m3u8 playlist")
		}

		finalURL := targetURL
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL.String()
		}

		var entry cachedPlaylist
		if IsMasterPlaylist(text) {
			entry = cachedPlaylist{
				isMaster:  true,
				cacheable: true,
				finalURL:  finalURL,
				content:   text,
			}
		} else {
			res := StripM3u8AdsWithTsProbe(sfCtx, text, finalURL, nil, s.client)
			isVOD := strings.Contains(text, "#EXT-X-ENDLIST") || rePlaylistVod.MatchString(text)
			entry = cachedPlaylist{
				isMaster:        false,
				cacheable:       isVOD,
				finalURL:        finalURL,
				content:         AbsolutizePlaylist(res.Content, finalURL),
				removedCount:    res.RemovedCount,
				removedDuration: res.RemovedDuration,
			}
		}

		if entry.cacheable {
			s.setCached(targetURL, entry)
		}
		return entry, nil
	})
	if err != nil {
		return cachedPlaylist{}, err
	}
	return val.(cachedPlaylist), nil
}

// Handler 提供 Gin HTTP 处理器。
type Handler struct {
	svc *Service
}

// NewHandler 创建 HLS 清洗处理器。
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

var HlsFilterHd = NewHandler(NewDefaultService())

func isValidPublicHTTPURL(raw string) bool {
	u, err := url.ParseRequestURI(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	return utils.IsSafeOutboundURL(raw)
}

// Clean 拉取并过滤指定 M3U8 清单中的广告切片，返回绝对地址清单。
func (h *Handler) Clean(c *gin.Context) {
	rawURL := strings.TrimSpace(c.Query("u"))
	if rawURL == "" {
		rawURL = strings.TrimSpace(c.Query("url"))
	}
	if !isValidPublicHTTPURL(rawURL) {
		c.Status(http.StatusBadRequest)
		return
	}

	entry, err := h.svc.fetchAndClean(c.Request.Context(), rawURL)
	if err != nil {
		c.Status(http.StatusBadGateway)
		return
	}

	body := entry.content
	if entry.isMaster {
		provideKey := strings.TrimSpace(c.Query("key"))
		body = RewriteMasterPlaylist(entry.content, entry.finalURL, func(subURL string) string {
			q := url.Values{}
			q.Set("u", subURL)
			if provideKey != "" {
				q.Set("key", provideKey)
			}
			return "/api/hls/clean?" + q.Encode()
		})
	}

	if entry.removedCount > 0 {
		c.Header("X-AdFilter-Removed", fmt.Sprintf("%d,%.1f", entry.removedCount, entry.removedDuration))
	}
	if entry.cacheable {
		c.Header("Cache-Control", "private, max-age=60")
	} else {
		c.Header("Cache-Control", "no-store")
	}
	c.Data(http.StatusOK, "application/vnd.apple.mpegurl; charset=utf-8", []byte(body))
}
