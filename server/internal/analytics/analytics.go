package analytics

import (
	"time"

	"server/internal/analytics/config"
	"server/internal/analytics/handler"
	"server/internal/analytics/ingest"
	"server/internal/analytics/telemetry"
	"server/internal/analytics/types"
	"server/internal/model"

	"github.com/gin-gonic/gin"
)

// Handler HTTP 处理器实例
var Handler = handler.Handler

// Start 启动异步采集队列与 Sentry 上报协程
func Start() {
	ingest.StartCollector()
	telemetry.StartSentryWorker()
}

// Shutdown 优雅停止采集队列与 Sentry 上报协程，并在超时窗口内排空缓冲事件
func Shutdown(timeout time.Duration) {
	ingest.Shutdown(timeout)
	telemetry.StopSentryWorker(timeout)
}

// IsCollecting 读取当前是否需要采集访问事件（Umami 已启用）
func IsCollecting() bool {
	return config.IsCollecting()
}

// SyncRuntime 全量同步遥测集成配置至内存原子状态
func SyncRuntime(cfg model.AnalyticsConfig) {
	config.SyncRuntime(cfg)
}

// GetConfig 读取遥测集成配置
func GetConfig() (model.AnalyticsConfig, error) {
	return config.GetConfig()
}

// SaveConfig 保存遥测集成配置
func SaveConfig(cfg model.AnalyticsConfig) error {
	return config.SaveConfig(cfg)
}

// PublicTelemetryConfig 返回下发给全端的非敏感遥测配置
func PublicTelemetryConfig() model.TelemetryPublicConfig {
	return config.PublicTelemetryConfig()
}

// FromContext 从 HTTP 请求构建埋点事件
func FromContext(c *gin.Context, elapsed time.Duration) *types.Event {
	return ingest.FromContext(c, elapsed)
}

// Collect 非阻塞投递事件至 Umami 转发队列
func Collect(evt *types.Event) {
	ingest.Collect(evt)
}

// ShouldSkip 判断基础噪声请求是否跳过访问日志输出
func ShouldSkip(method, path string, status int) bool {
	return ingest.ShouldSkip(method, path, status)
}

// IPPreview 生成脱敏展示 IP
func IPPreview(ip string) string {
	return ingest.IPPreview(ip)
}

// CaptureServerError 异步上报服务端异常或 5xx 错误至 Sentry
func CaptureServerError(method, path string, status int, elapsed time.Duration, msg, stack string) {
	telemetry.CaptureServerError(method, path, status, elapsed, msg, stack)
}

// CaptureSlowRequest 按采样率上报超时慢请求至 Sentry
func CaptureSlowRequest(method, path string, status int, elapsed time.Duration) {
	telemetry.CaptureSlowRequest(method, path, status, elapsed)
}

// GinPanicRecovery 拦截 HTTP Panic 并异步上报至 Sentry
func GinPanicRecovery(c *gin.Context, recovered any) {
	telemetry.GinPanicRecovery(c, recovered)
}
