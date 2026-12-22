package handler

import (
	"net/http"

	"server/internal/analytics/config"
	"server/internal/analytics/ingest"
	"server/internal/analytics/telemetry"
	"server/internal/analytics/types"
	"server/internal/model"
	"server/internal/model/dto"

	"github.com/gin-gonic/gin"
)

const trackViewMaxBody = 4 << 10

// AnalyticsHandler 提供公开埋点转发与服务集成管理接口
type AnalyticsHandler struct{}

var Handler = new(AnalyticsHandler)

// TrackView 公开页面埋点上报接口（启用 Umami 时直接入队转发，零本地落库）
func (h *AnalyticsHandler) TrackView(c *gin.Context) {
	if !config.IsCollecting() {
		dto.SuccessOnlyMsg("ok", c)
		return
	}
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(nil, c.Request.Body, trackViewMaxBody)
	}
	var body types.TrackViewPayload
	if err := c.ShouldBindJSON(&body); err != nil {
		dto.SuccessOnlyMsg("ok", c)
		return
	}
	ingest.TrackPagePayload(c, body)
	dto.SuccessOnlyMsg("ok", c)
}

// GetSentryConfig 读取 Sentry 集成配置
func (h *AnalyticsHandler) GetSentryConfig(c *gin.Context) {
	cfg, err := config.GetAndSync()
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(cfg.Sentry, "Sentry 配置获取成功", c)
}

// UpdateSentryConfig 更新 Sentry 集成配置（不影响 Umami）
func (h *AnalyticsHandler) UpdateSentryConfig(c *gin.Context) {
	var req model.SentryConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	// 在事务外先完成参数规范化与校验，避免持锁执行外部校验
	normalizedSentry := config.NormalizeConfig(model.AnalyticsConfig{Sentry: req}).Sentry
	if normalizedSentry.Enabled {
		if _, err := telemetry.ParseSentryDSN(normalizedSentry.DSN); err != nil {
			dto.Failed(err.Error(), c)
			return
		}
	}
	next, err := config.UpdateConfig(func(stored *model.AnalyticsConfig) error {
		stored.Sentry = req
		return nil
	})
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(next.Sentry, "Sentry 配置已保存", c)
}

// TestSentryIntegration 测试 Sentry DSN 上报连通性
func (h *AnalyticsHandler) TestSentryIntegration(c *gin.Context) {
	var req model.SentryConfig
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			dto.Failed("请求参数异常", c)
			return
		}
	}
	if req.DSN == "" {
		req.DSN = config.CurrentConfig().Sentry.DSN
	}
	if err := telemetry.SendSentryTest(req); err != nil {
		dto.Failed("Sentry 测试上报失败: "+err.Error(), c)
		return
	}
	dto.SuccessOnlyMsg("Sentry 测试事件已发送", c)
}

// GetUmamiConfig 读取 Umami 集成配置
func (h *AnalyticsHandler) GetUmamiConfig(c *gin.Context) {
	cfg, err := config.GetAndSync()
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(cfg.Umami, "Umami 配置获取成功", c)
}

// UpdateUmamiConfig 更新 Umami 集成配置（不影响 Sentry）
func (h *AnalyticsHandler) UpdateUmamiConfig(c *gin.Context) {
	var req model.UmamiConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	// 在事务外完成规范化与域名/地址校验，避免持有 MySQL FOR UPDATE 行锁期间执行 DNS 解析
	normalizedUmami := config.NormalizeConfig(model.AnalyticsConfig{Umami: req}).Umami
	if normalizedUmami.Enabled {
		if err := telemetry.ValidateUmamiConfig(normalizedUmami); err != nil {
			dto.Failed(err.Error(), c)
			return
		}
	}
	next, err := config.UpdateConfig(func(stored *model.AnalyticsConfig) error {
		stored.Umami = req
		return nil
	})
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(next.Umami, "Umami 配置已保存", c)
}

// TestUmamiIntegration 测试 Umami 上报连通性
func (h *AnalyticsHandler) TestUmamiIntegration(c *gin.Context) {
	var req model.UmamiConfig
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			dto.Failed("请求参数异常", c)
			return
		}
	}
	if req.WebsiteId == "" {
		req.WebsiteId = config.CurrentConfig().Umami.WebsiteId
	}
	if req.Host == "" {
		req.Host = config.CurrentConfig().Umami.Host
	}
	if err := telemetry.SendUmamiTest(req); err != nil {
		dto.Failed("Umami 测试上报失败: "+err.Error(), c)
		return
	}
	dto.SuccessOnlyMsg("Umami 测试事件已发送", c)
}
