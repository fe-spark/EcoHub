package httpx

import (
	"net/http"
	"regexp"
	"strings"

	"server/internal/config"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
)

const browserDeviceCookie = "ecohub_browser_device"

var browserDevicePattern = regexp.MustCompile(`^[A-Za-z0-9]{32}$`)

func BrowserDeviceID(c *gin.Context) (string, error) {
	if id, _ := c.Cookie(browserDeviceCookie); browserDevicePattern.MatchString(id) {
		return id, nil
	}
	return utils.RandomString(16)
}

func SetBrowserDeviceCookie(c *gin.Context, id string) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(browserDeviceCookie, id, 365*24*3600, "/", "", useSecureCookie(c), true)
}

func useSecureCookie(c *gin.Context) bool {
	if c.Request.TLS != nil {
		return true
	}
	return utils.IsTrustedForwardedPeer(c.Request.RemoteAddr) && forwardedProto(c.GetHeader("X-Forwarded-Proto")) == "https"
}

func forwardedProto(header string) string {
	header = strings.TrimSpace(header)
	if i := strings.Index(header, ","); i >= 0 {
		header = strings.TrimSpace(header[:i])
	}
	if header != "http" && header != "https" {
		return ""
	}
	return header
}

// SetAuthCookie 写入登录令牌。
func SetAuthCookie(c *gin.Context, token string) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(config.AuthCookieName, token, config.AuthTokenExpires*3600, "/", "", useSecureCookie(c), true)
}

// ClearAuthCookie 清除登录令牌。
func ClearAuthCookie(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(config.AuthCookieName, "", -1, "/", "", useSecureCookie(c), true)
}

// ReadAuthToken 从 Cookie、Authorization 或 Token 头读取登录令牌。
func ReadAuthToken(c *gin.Context) string {
	authToken, _ := c.Cookie(config.AuthCookieName)
	if authToken != "" {
		return authToken
	}
	authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
	if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	if authHeader != "" {
		return authHeader
	}
	return strings.TrimSpace(c.GetHeader("Token"))
}
