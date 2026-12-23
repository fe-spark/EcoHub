package httpx

import "strings"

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
