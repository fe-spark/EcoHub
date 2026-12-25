package live

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"server/internal/infra/db"

	"golang.org/x/sync/singleflight"
)

const (
	maxLogoBytes      = 2 << 20  // 单图上限 2MB
	maxLogoEntries    = 4096     // 白名单上限
	logoCacheMaxBytes = 16 << 20 // 台标字节缓存总上限 16MB
	logoCacheTTL      = 30 * time.Minute
)

type logoProxyEntry struct {
	targetURL    string
	allowPrivate bool
	token        string
}

type cachedLogo struct {
	data        []byte
	contentType string
	expiresAt   time.Time
}

var (
	logoProxyMu      sync.RWMutex
	logoProxyEntries = make(map[string]logoProxyEntry)
	logoProxyLoaded  bool

	logoDataCacheMu sync.Mutex
	logoDataCache   = make(map[string]cachedLogo)
	logoCacheBytes  int
	logoFetchGroup  singleflight.Group
)

func computeLogoHash(rawURL string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawURL)))
	return hex.EncodeToString(sum[:8])
}

func clearLogoDataCache() {
	logoDataCacheMu.Lock()
	logoDataCache = make(map[string]cachedLogo)
	logoCacheBytes = 0
	logoDataCacheMu.Unlock()
}

func getCachedLogo(hash string) ([]byte, string, bool) {
	now := time.Now()
	logoDataCacheMu.Lock()
	defer logoDataCacheMu.Unlock()
	item, ok := logoDataCache[hash]
	if !ok {
		return nil, "", false
	}
	if now.After(item.expiresAt) {
		logoCacheBytes -= len(item.data)
		delete(logoDataCache, hash)
		return nil, "", false
	}
	return item.data, item.contentType, true
}

func putCachedLogo(hash string, data []byte, contentType string) {
	if len(data) == 0 || len(data) > logoCacheMaxBytes/4 {
		return
	}
	now := time.Now()
	logoDataCacheMu.Lock()
	defer logoDataCacheMu.Unlock()
	if old, ok := logoDataCache[hash]; ok {
		logoCacheBytes -= len(old.data)
		delete(logoDataCache, hash)
	}
	// 先清过期项，再在超总容量时淘汰最早过期的条目
	for k, v := range logoDataCache {
		if now.After(v.expiresAt) {
			logoCacheBytes -= len(v.data)
			delete(logoDataCache, k)
		}
	}
	for logoCacheBytes+len(data) > logoCacheMaxBytes && len(logoDataCache) > 0 {
		var victimKey string
		var victimExp time.Time
		for k, v := range logoDataCache {
			if victimKey == "" || v.expiresAt.Before(victimExp) {
				victimKey = k
				victimExp = v.expiresAt
			}
		}
		if victimKey == "" {
			break
		}
		logoCacheBytes -= len(logoDataCache[victimKey].data)
		delete(logoDataCache, victimKey)
	}
	logoDataCache[hash] = cachedLogo{
		data:        data,
		contentType: contentType,
		expiresAt:   now.Add(logoCacheTTL),
	}
	logoCacheBytes += len(data)
}

func resetProxiedLogosIfVersion(verBefore uint64, entries map[string]logoProxyEntry) bool {
	logoProxyMu.Lock()
	defer logoProxyMu.Unlock()
	if liveChannelsCache.version() != verBefore {
		return false
	}
	logoProxyEntries = entries
	logoProxyLoaded = true
	return true
}

func invalidateProxiedLogos() {
	logoProxyMu.Lock()
	logoProxyEntries = make(map[string]logoProxyEntry)
	logoProxyLoaded = false
	logoProxyMu.Unlock()
	clearLogoDataCache()
}

func lookupProxiedLogo(hash string) (logoProxyEntry, bool, bool) {
	logoProxyMu.RLock()
	loaded := logoProxyLoaded
	entry, ok := logoProxyEntries[strings.TrimSpace(hash)]
	logoProxyMu.RUnlock()
	return entry, ok, loaded
}

// resolveLogoProxyPolicy 判断台标是否需要反代及是否允许走内网直连：
// - 内网/环回台标仅在开启 allowPrivateNet 且与托管源同源时放行，阻断外部 M3U 夹带跨源内网地址 SSRF；
// - 公网 HTTP 台标在 allowPrivateNet 开启时走公网安全拨号反代解决混合内容（allowPrivate=false）。
func resolveLogoProxyPolicy(srcURI, logoVal string, allowPrivateNet bool) (allowPrivate, needProxy bool) {
	trimmed := strings.TrimSpace(logoVal)
	if trimmed == "" {
		return false, false
	}
	if isPrivateOrLocalURL(trimmed) {
		if allowPrivateNet && isSameOriginURL(srcURI, trimmed) {
			return true, true
		}
		return false, false
	}
	if allowPrivateNet && strings.HasPrefix(strings.ToLower(trimmed), "http://") {
		return false, true
	}
	return false, false
}

// FetchProxiedLogo 仅允许反代服务端已登记的白名单台标地址，合并并发回源并做有界缓存
func (s *LiveService) FetchProxiedLogo(hash string) ([]byte, string, error) {
	key := strings.TrimSpace(hash)
	entry, ok, loaded := lookupProxiedLogo(key)
	if !ok && !loaded && db.Mdb != nil {
		// 服务重启且频道命中 Redis 缓存时，内存白名单尚未加载，合并并发重建一次即可
		_, _, _ = liveSfGroup.Do("rehydrate-logos", func() (any, error) {
			verBefore := liveChannelsCache.version()
			_, err := buildPublicChannelsFromDB(verBefore)
			return nil, err
		})
		entry, ok, _ = lookupProxiedLogo(key)
	}
	if !ok {
		return nil, "", errors.New("台标不存在")
	}
	if data, ct, hit := getCachedLogo(key); hit {
		return data, ct, nil
	}

	type fetchResult struct {
		data []byte
		ct   string
	}
	val, err, _ := logoFetchGroup.Do(key, func() (any, error) {
		if data, ct, hit := getCachedLogo(key); hit {
			return fetchResult{data: data, ct: ct}, nil
		}
		data, contentType, fetchErr := liveGETBytes(
			nil,
			entry.targetURL,
			8*time.Second,
			maxLogoBytes,
			entry.allowPrivate,
			entry.token,
		)
		if fetchErr != nil {
			return fetchResult{}, fetchErr
		}
		ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
		detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0]))
		if ct == "" {
			ct = detected
		}
		if !isAllowedLogoMIME(ct) || strings.HasPrefix(detected, "text/") || strings.Contains(detected, "html") || strings.Contains(detected, "xml") {
			return fetchResult{}, errors.New("不支持的图片类型")
		}
		putCachedLogo(key, data, ct)
		return fetchResult{data: data, ct: ct}, nil
	})
	if err != nil {
		return nil, "", err
	}
	res := val.(fetchResult)
	return res.data, res.ct, nil
}

func isAllowedLogoMIME(ct string) bool {
	switch ct {
	case "image/png", "image/jpeg", "image/webp", "image/gif", "image/x-icon", "image/vnd.microsoft.icon", "image/avif":
		return true
	default:
		return false
	}
}
