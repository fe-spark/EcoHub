package model

import "gorm.io/gorm"

// ProxyModuleScope 细粒度生效模块配置
type ProxyModuleScope struct {
	Spider  bool `json:"spider"`  // 采集站爬虫
	TMDB    bool `json:"tmdb"`    // TMDB 刮削
	Notify  bool `json:"notify"`  // Telegram 通知
	Upgrade bool `json:"upgrade"` // GitHub 版本检查
	// Danmaku 弹幕抓取（弹弹play 兼容接口）。默认关闭：旧配置没有此字段时解析为 false，
	// 保持升级前的直连行为，也避免自建在内网的 danmu-api 被转发到代理上。
	Danmaku   bool `json:"danmaku"`
	HlsFilter bool `json:"hlsFilter"` // 云端 HLS 广告过滤（默认直连）
	Sentry    bool `json:"sentry"`    // Sentry 错误与性能上报（默认直连）
	Umami     bool `json:"umami"`     // Umami 行为与流量转发（默认直连）
	Live      bool `json:"live"`      // 电视直播源、IPTV-API 与 EPG 拉取（默认直连）
}

// ProxyConfig 统一网络代理配置
type ProxyConfig struct {
	Enabled  bool             `json:"enabled"`  // 是否启用代理
	ProxyURL string           `json:"proxyUrl"` // 代理地址 (http://, https://, socks5://)
	Modules  ProxyModuleScope `json:"modules"`  // 各模块代理开关
}

// PublicProxyConfig 管理端读取的脱敏代理配置
type PublicProxyConfig struct {
	ProxyConfig
	HasAuth bool `json:"hasAuth"`
}

// ProxyConfigRecord 代理配置持久化模型 (MySQL)
type ProxyConfigRecord struct {
	gorm.Model
	Payload string `gorm:"type:text"`
}

func (ProxyConfigRecord) TableName() string {
	return TableProxyConfig
}

// ProxyTestReq 连通测试请求（移除自定义 Target 彻底杜绝 SSRF）
type ProxyTestReq struct {
	ProxyURL     string `json:"proxyUrl"`
	PreserveAuth bool   `json:"preserveAuth"`
}
