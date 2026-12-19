package middleware

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"server/internal/config"
	"server/internal/httpx"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"
	"server/internal/user"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
)

const (
	provideAccessContext  = "provide_access"
	provideKeyMaxFailures = 10
	provideKeyWindow      = 5 * time.Minute
	provideKeyLockDur     = 60 * time.Second
	provideKeyMaxEntries  = 4096
	provideKeyEvictBatch  = provideKeyMaxEntries / 8
)

type ProvideAccess struct {
	Mode model.SubscriptionMode
	Key  string
}

func AuthorizedProvideAccess(c *gin.Context) ProvideAccess {
	value, _ := c.Get(provideAccessContext)
	access, _ := value.(ProvideAccess)
	return access
}

type provideKeyAttemptState struct {
	fails     int
	lockUntil time.Time
	lastSeen  time.Time
}

var (
	provideKeyFailMu    sync.Mutex
	provideKeyFailState = map[string]provideKeyAttemptState{}
)

func extractProvideKey(c *gin.Context) string {
	key := strings.TrimSpace(c.Query("key"))
	if key == "" {
		key = strings.TrimSpace(c.GetHeader("X-Provide-Key"))
	}
	return key
}

func rateLimitClientKey(c *gin.Context) string {
	return utils.NormalizeClientIPKey(realClientIP(c))
}

func isProvideKeyAllowed(clientIP string) bool {
	now := time.Now()
	provideKeyFailMu.Lock()
	defer provideKeyFailMu.Unlock()
	st, ok := provideKeyFailState[clientIP]
	if !ok {
		return true
	}
	if now.Before(st.lockUntil) {
		return false
	}
	if now.Sub(st.lastSeen) > provideKeyWindow {
		delete(provideKeyFailState, clientIP)
	}
	return true
}

func recordProvideKeyFailure(clientIP string) bool {
	now := time.Now()
	provideKeyFailMu.Lock()
	defer provideKeyFailMu.Unlock()
	if _, exists := provideKeyFailState[clientIP]; !exists && len(provideKeyFailState) >= provideKeyMaxEntries {
		cutoff := now.Add(-provideKeyWindow)
		for k, st := range provideKeyFailState {
			if st.lastSeen.Before(cutoff) && !now.Before(st.lockUntil) {
				delete(provideKeyFailState, k)
			}
		}
		// 窗口期内大量独立 IP 涌入时强制淘汰一批，保证 map 规模受控且不每次退化为全表扫描
		if len(provideKeyFailState) >= provideKeyMaxEntries {
			evict := provideKeyEvictBatch
			if overflow := len(provideKeyFailState) - provideKeyMaxEntries + 1; overflow > evict {
				evict = overflow
			}
			for k, st := range provideKeyFailState {
				if evict <= 0 {
					break
				}
				if now.Before(st.lockUntil) {
					continue
				}
				delete(provideKeyFailState, k)
				evict--
			}
			for k := range provideKeyFailState {
				if evict <= 0 {
					break
				}
				delete(provideKeyFailState, k)
				evict--
			}
		}
	}
	st := provideKeyFailState[clientIP]
	if !st.lastSeen.IsZero() && now.Sub(st.lastSeen) > provideKeyWindow {
		st = provideKeyAttemptState{}
	}
	st.fails++
	st.lastSeen = now
	locked := false
	if st.fails >= provideKeyMaxFailures {
		st.lockUntil = now.Add(provideKeyLockDur)
		locked = true
	}
	provideKeyFailState[clientIP] = st
	return locked
}

func clearProvideKeyFailures(clientIP string) {
	provideKeyFailMu.Lock()
	defer provideKeyFailMu.Unlock()
	delete(provideKeyFailState, clientIP)
}

func resetProvideKeyRateLimit() {
	provideKeyFailMu.Lock()
	defer provideKeyFailMu.Unlock()
	provideKeyFailState = map[string]provideKeyAttemptState{}
}

func clearAuthCookieIfPresent(c *gin.Context) {
	if cookieToken, err := c.Cookie(config.AuthCookieName); err == nil && cookieToken != "" {
		httpx.ClearAuthCookie(c)
	}
}

// resolveAuthenticatedUser 统一校验 Web 端登录态（JWT + 会话 + 账号状态 + 角色一致）。
func resolveAuthenticatedUser(c *gin.Context, clearCookie bool) (uc *utils.UserClaims, statusCode int, msg string) {
	authToken := httpx.ReadAuthToken(c)
	if authToken == "" {
		return nil, http.StatusUnauthorized, "该站点已开启私有化访问，请先登录账号"
	}
	parsed, err := utils.ParseToken(authToken)
	if err == nil && parsed != nil && parsed.UserID > 0 {
		tokenStatus, tokenErr := user.UserSvc.VerifyToken(parsed.UserID, parsed.Role, authToken)
		if tokenErr != nil {
			return nil, http.StatusServiceUnavailable, "登录状态暂不可用"
		}
		if tokenStatus == user.TokenValid {
			status, role, statusErr := user.UserSvc.AccountGate(parsed.UserID)
			if statusErr != nil {
				return nil, http.StatusServiceUnavailable, "登录状态暂不可用"
			}
			if status != 0 {
				_ = user.UserSvc.ClearUserSessions(parsed.UserID)
				if clearCookie {
					clearAuthCookieIfPresent(c)
				}
				return nil, http.StatusUnauthorized, "账号已被禁用"
			}
			if parsed.Role != role {
				_ = user.UserSvc.UserLogout(parsed.UserID, parsed.Role, authToken)
				if clearCookie {
					clearAuthCookieIfPresent(c)
				}
				return nil, http.StatusUnauthorized, "身份验证信息已失效,请重新登录!!!"
			}
			parsed.Role = role
			return parsed, http.StatusOK, ""
		}
	}
	if clearCookie {
		clearAuthCookieIfPresent(c)
	}
	return nil, http.StatusUnauthorized, "该站点已开启私有化访问，请先登录账号"
}

func setAuthenticatedUser(c *gin.Context, uc *utils.UserClaims) {
	c.Set(config.AuthUserClaims, uc)
	c.Set("user_id", uc.UserID)
	c.Set("role", uc.Role)
}

// verifyAccountSubscriptionKey 校验个人专属订阅链接（s_ 前缀），含失败限流。
func verifyAccountSubscriptionKey(c *gin.Context, key string) (ProvideAccess, int, string, bool) {
	ip := rateLimitClientKey(c)
	if !isProvideKeyAllowed(ip) {
		return ProvideAccess{}, http.StatusTooManyRequests, "订阅密钥尝试过于频繁，请稍后再试", false
	}
	if !strings.HasPrefix(key, "s_") {
		recordProvideKeyFailure(ip)
		return ProvideAccess{}, http.StatusForbidden, "账号订阅链接无效或已失效", false
	}
	matched, err := user.ValidateViewerSubscription(c.Request.Context(), key)
	if err != nil {
		return ProvideAccess{}, http.StatusServiceUnavailable, "暂时无法验证订阅，请稍后重试", false
	}
	if !matched {
		recordProvideKeyFailure(ip)
		return ProvideAccess{}, http.StatusForbidden, "账号订阅链接无效或已失效", false
	}
	clearProvideKeyFailures(ip)
	return ProvideAccess{Mode: model.SubscriptionAccount, Key: key}, http.StatusOK, "", true
}

// HasValidPrivateRequestAuth 校验当前请求是否携带有效登录态，不写响应。
func HasValidPrivateRequestAuth(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	uc, _, _ := resolveAuthenticatedUser(c, false)
	return uc != nil
}

// PrivateAccessGuard 前台登录访问守卫
// 当后台开启「前台需登录访问」时，前台业务接口必须携带有效登录态。
func PrivateAccessGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg, err := repobase.GetSiteBasic()
		if err != nil {
			dto.Failed("站点配置读取失败", c)
			c.Abort()
			return
		}
		if !cfg.PrivateAccess {
			c.Next()
			return
		}
		uc, statusCode, msg := resolveAuthenticatedUser(c, true)
		if uc == nil {
			data := any(gin.H{"private_access": true})
			if statusCode == http.StatusServiceUnavailable {
				data = nil
			}
			dto.CustomResult(statusCode, dto.FAILED, data, msg, c)
			c.Abort()
			return
		}
		setAuthenticatedUser(c, uc)
		c.Next()
	}
}

// HlsCleanGuard HLS 过滤子清单守卫：
// - 前台无需登录，或第三方订阅为「站点共享订阅（免密）」时直接放行；
// - 「仅账号专属订阅」模式下支持携带有效 s_ 个人链接或有效登录态；
// - 「关闭」第三方订阅时仅支持有效登录态。
func HlsCleanGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg, err := repobase.GetSiteBasic()
		if err != nil {
			dto.Failed("站点配置读取失败", c)
			c.Abort()
			return
		}
		mode := cfg.SubscriptionMode()
		if !cfg.PrivateAccess || mode == model.SubscriptionLegacy {
			c.Next()
			return
		}
		if mode == model.SubscriptionAccount {
			if key := extractProvideKey(c); key != "" {
				access, statusCode, msg, ok := verifyAccountSubscriptionKey(c, key)
				if !ok {
					dto.CustomResult(statusCode, dto.FAILED, gin.H{"private_access": true}, msg, c)
					c.Abort()
					return
				}
				c.Header("Cache-Control", "private, no-store")
				c.Set(provideAccessContext, access)
				c.Next()
				return
			}
		}
		uc, statusCode, msg := resolveAuthenticatedUser(c, true)
		if uc == nil {
			data := any(gin.H{"private_access": true})
			if statusCode == http.StatusServiceUnavailable {
				data = nil
			}
			dto.CustomResult(statusCode, dto.FAILED, data, msg, c)
			c.Abort()
			return
		}
		setAuthenticatedUser(c, uc)
		c.Next()
	}
}

// ProvideKeyGuard 第三方订阅接口守卫（三态完全由 SubscriptionMode 决定）：
// 1. disabled：拒绝所有订阅接口
// 2. legacy（站点共享订阅）：免密钥，直接放行
// 3. account（仅账号专属订阅）：必须携带有效的 s_ 个人链接，且禁止访问 /api/provide/app
func ProvideKeyGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg, err := repobase.GetSiteBasic()
		if err != nil {
			dto.Failed("站点配置读取失败", c)
			c.Abort()
			return
		}
		switch cfg.SubscriptionMode() {
		case model.SubscriptionDisabled:
			dto.CustomResult(http.StatusForbidden, dto.FAILED, nil, "站点已关闭第三方订阅", c)
			c.Abort()
			return
		case model.SubscriptionLegacy:
			c.Set(provideAccessContext, ProvideAccess{Mode: model.SubscriptionLegacy})
			c.Next()
			return
		case model.SubscriptionAccount:
			if c.FullPath() == "/api/provide/app" {
				dto.CustomResult(http.StatusForbidden, dto.FAILED, nil, "账号专属订阅不支持 App 源", c)
				c.Abort()
				return
			}
			key := extractProvideKey(c)
			if key == "" {
				dto.CustomResult(http.StatusUnauthorized, dto.FAILED, nil, "该软件源已开启账号专属订阅，请使用个人订阅链接", c)
				c.Abort()
				return
			}
			access, statusCode, msg, ok := verifyAccountSubscriptionKey(c, key)
			if !ok {
				dto.CustomResult(statusCode, dto.FAILED, nil, msg, c)
				c.Abort()
				return
			}
			c.Header("Cache-Control", "private, no-store")
			c.Set(provideAccessContext, access)
			c.Next()
			return
		}
	}
}
