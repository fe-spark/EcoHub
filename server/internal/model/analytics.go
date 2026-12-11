package model

import "gorm.io/gorm"

// SentryConfig Sentry 错误与性能监控配置
type SentryConfig struct {
	Enabled          bool    `json:"enabled"`
	DSN              string  `json:"dsn"`
	Environment      string  `json:"environment"`
	TracesSampleRate float64 `json:"tracesSampleRate"`
}

// UmamiConfig Umami 行为与流量统计配置
type UmamiConfig struct {
	Enabled   bool   `json:"enabled"`
	Host      string `json:"host"`
	WebsiteId string `json:"websiteId"`
}

// SentryPublicConfig 下发给客户端的非敏感 Sentry 运行配置
type SentryPublicConfig struct {
	Enabled          bool    `json:"enabled"`
	DSN              string  `json:"dsn"`
	Environment      string  `json:"environment"`
	TracesSampleRate float64 `json:"tracesSampleRate"`
}

// TelemetryPublicConfig 随 /api/config/basic 下发至全端的遥测状态
type TelemetryPublicConfig struct {
	AnalyticsEnabled bool               `json:"analyticsEnabled"`
	Sentry           SentryPublicConfig `json:"sentry"`
}

// AnalyticsConfig 监控与统计服务集成配置
type AnalyticsConfig struct {
	Sentry SentryConfig `json:"sentry"`
	Umami  UmamiConfig  `json:"umami"`
}

// DefaultAnalyticsConfig 默认全部关闭，保持最高性能与零开销
func DefaultAnalyticsConfig() AnalyticsConfig {
	return AnalyticsConfig{
		Sentry: SentryConfig{
			Enabled:          false,
			Environment:      "production",
			TracesSampleRate: 0.1,
		},
		Umami: UmamiConfig{
			Enabled: false,
			Host:    "https://cloud.umami.is",
		},
	}
}

// AnalyticsConfigRecord 集成配置持久化模型 (MySQL)
type AnalyticsConfigRecord struct {
	gorm.Model
	Payload string `gorm:"type:text"`
}

func (AnalyticsConfigRecord) TableName() string {
	return TableAnalyticsConfig
}
