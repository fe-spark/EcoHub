package httpx

import (
	"errors"
	"strings"

	"server/internal/utils"

	"github.com/gin-gonic/gin"
)

// ErrMissingBaseURL 无法从当前请求解析合法域名时返回。
var ErrMissingBaseURL = errors.New("无法解析当前请求域名，请检查反向代理 Host/X-Forwarded-Host 配置")

// ResolveRequestBaseURL 统一从可信反向代理头或当前请求 Host 解析站点基准地址。
func ResolveRequestBaseURL(c *gin.Context) (string, error) {
	if c == nil || c.Request == nil {
		return "", ErrMissingBaseURL
	}
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if utils.IsTrustedForwardedPeer(c.Request.RemoteAddr) {
		if forwardedProto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); forwardedProto != "" {
			if i := strings.IndexByte(forwardedProto, ','); i >= 0 {
				forwardedProto = strings.TrimSpace(forwardedProto[:i])
			}
			forwardedProto = strings.ToLower(forwardedProto)
			if forwardedProto != "http" && forwardedProto != "https" {
				return "", errors.New("无法解析当前请求协议")
			}
			scheme = forwardedProto
		}
	}

	host := utils.ResolveRequestHost(c.Request)
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\@?#") {
		return "", ErrMissingBaseURL
	}
	return scheme + "://" + host, nil
}

// IsAppUserAgent 判断 User-Agent 是否来自 EcoHub 原生客户端（Android / iOS / HarmonyOS）。
func IsAppUserAgent(ua string) bool {
	return strings.Contains(ua, "EcoHub-iOS") ||
		strings.Contains(ua, "EcoHub-IOS") ||
		strings.Contains(ua, "EcoHub-OHOS") ||
		strings.Contains(ua, "EcoHub-Android") ||
		strings.Contains(ua, "EcoHub-App") ||
		strings.Contains(ua, "EcoHubApp") ||
		strings.Contains(ua, "EcoHub/")
}
