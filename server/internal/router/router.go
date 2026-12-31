package router

import (
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"server/internal/admin"
	"server/internal/admin/upgrade"
	"server/internal/analytics"
	"server/internal/config"
	"server/internal/film"
	"server/internal/hlsfilter"
	"server/internal/infra/syslog"
	"server/internal/live"
	"server/internal/middleware"
	"server/internal/notify"
	"server/internal/portal"
	"server/internal/tmdb"
	"server/internal/user"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
	"server/internal/backup"
	"server/internal/banner"
	"server/internal/collectctl"
	"server/internal/danmaku"
	"server/internal/file"
	"server/internal/mapping"
	"server/internal/proxy"
	"server/internal/recommend"
	"server/internal/siteops"
)

func serveFilmPicture(c *gin.Context) {
	name := filepath.Base(c.Param("name"))
	if !utils.IsGalleryImage(name) {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.File(filepath.Join(config.FilmPictureUploadDir, name))
}

func SetupRouter() *gin.Engine {
	// 部分运行环境系统 mime 库可能缺失 webp/ico，主动注册保证图库可渲染
	_ = mime.AddExtensionType(".webp", "image/webp")
	_ = mime.AddExtensionType(".ico", "image/x-icon")

	r := gin.New()
	if err := r.SetTrustedProxies(config.TrustedProxies); err != nil {
		syslog.Warnf("[HTTP] 设置 TrustedProxies 失败，回退本地环回: %v", err)
		_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1"})
	}
	r.Use(middleware.AccessLog())
	r.Use(gin.CustomRecovery(analytics.GinPanicRecovery))
	r.Use(middleware.Cors())
	r.Use(httpPolicyMiddleware())
	r.Use(maintenanceGuardMiddleware())

	r.GET(config.FilmPictureAccess+"*name", serveFilmPicture)

	api := r.Group("/api")

	api.GET(`/health`, healthCheckHandler)
	api.HEAD(`/health`, healthCheckHandler)
	api.GET(`/config/basic`, admin.ManageHd.SiteBasicConfig)
	api.POST(`/login`, user.UserHd.Login)
	api.POST(`/logout`, middleware.AuthToken(), user.UserHd.Logout)

	api.GET("/register/config", user.UserHd.RegistrationMode)
	api.POST("/register/email-code", user.UserHd.SendRegisterEmailCode)
	api.POST("/register", user.UserHd.Register)
	account := api.Group("/account", middleware.AuthToken(), middleware.PersonalAccountAccess())
	account.GET("/info", user.UserHd.UserInfo)
	account.POST("/profile", user.UserHd.ViewerProfile)
	account.POST("/avatar", user.UserHd.UploadAvatar)
	account.GET("/subscription", user.UserHd.OwnSubscription)
	account.POST("/subscription/request", user.UserHd.SubmitSubscriptionRequest)
	account.POST("/history/remove", user.UserHd.RemoveLibraryItems)
	account.POST("/favorites/remove", user.UserHd.RemoveLibraryItems)
	account.GET("/devices", user.UserHd.ViewerDevices)
	account.DELETE("/devices/:id", user.UserHd.RemoveViewerDevice)
	account.GET("/history", user.UserHd.WatchHistory)
	account.PUT("/history/:mid", user.UserHd.SaveWatchProgress)
	account.DELETE("/history/:mid", user.UserHd.RemoveWatchProgress)
	account.DELETE("/history", user.UserHd.ClearWatchHistory)
	account.GET("/favorites", user.UserHd.Favorites)
	account.PUT("/favorites/:mid", user.UserHd.AddFavorite)
	account.DELETE("/favorites/:mid", user.UserHd.RemoveFavorite)

	// HLS 过滤子清单与直播台标反代单独守卫：前台需登录访问时兼容登录态或有效订阅密钥（含个人 s_ 链接）
	api.GET(`/hls/clean`, middleware.HlsCleanGuard(), hlsfilter.HlsFilterHd.Clean)
	api.GET(`/live/logo/:hash`, middleware.HlsCleanGuard(), live.LiveHd.ServeProxiedLogo)
	api.GET(`/live/stream/:hash`, middleware.HlsCleanGuard(), live.LiveHd.ServeProxiedStream)
	api.GET(`/live/stream-seg`, middleware.HlsCleanGuard(), live.LiveHd.ServeProxiedStreamSegment)

	// 前台业务接口，开启前台需登录访问时仅校验有效登录态
	frontApi := api.Group("/", middleware.PrivateAccessGuard())
	{
		frontApi.GET("/profile-avatar/:id/:revision", user.UserHd.ServeAvatar)
		frontApi.GET(`/home`, portal.IndexHd.Index)
		frontApi.GET(`/daily-updates`, portal.IndexHd.DailyUpdates)
		frontApi.GET(`/categories`, portal.IndexHd.CategoriesInfo)
		frontApi.GET(`/categories/overview`, portal.IndexHd.FilmClassify)
		frontApi.GET(`/films/play-info`, portal.IndexHd.FilmPlayInfo)
		frontApi.GET(`/films/related`, portal.IndexHd.FilmRelate)
		frontApi.GET(`/films/search`, portal.IndexHd.SearchFilm)
		frontApi.GET(`/films/filter`, portal.IndexHd.FilmTagSearch)
		frontApi.GET(`/search/hot-keywords`, portal.IndexHd.HotKeywords)
		frontApi.POST(`/stats/view`, analytics.Handler.TrackView)
		frontApi.GET(`/film/danmaku`, danmaku.DanmakuHd.GetDanmaku)
		frontApi.POST(`/film/danmaku`, danmaku.DanmakuHd.PostDanmaku)
		frontApi.GET(`/live/channels`, live.LiveHd.GetPublicChannels)
		frontApi.GET(`/live/epg/now`, live.LiveHd.GetPublicEpgNow)
		frontApi.GET(`/live/epg`, live.LiveHd.GetPublicChannelEpg)
	}

	manageRoute := api.Group(`/manage`)
	manageRoute.Use(middleware.AuthToken(), middleware.ManageAccess(), middleware.WriteAccess())
	{
		manageRoute.GET(`/index`, admin.ManageHd.ManageIndex)
		manageRoute.GET(`/version`, admin.ManageHd.AppVersion)
		manageRoute.POST(`/version/upgrade`, middleware.AdminAccess(), admin.ManageHd.UpgradeApp)

		// 系统相关
		sysConfig := manageRoute.Group(`/config`)
		{
			sysConfig.GET(`/basic`, admin.ManageHd.SiteBasicConfig)
			sysConfig.POST(`/basic`, middleware.AdminAccess(), admin.ManageHd.UpdateSiteBasic)

			sysConfig.GET(`/access`, middleware.AdminAccess(), admin.ManageHd.SiteAccessConfig)
			sysConfig.POST(`/access`, middleware.AdminAccess(), admin.ManageHd.UpdateSiteAccess)

			sysConfig.GET(`/media-proxy`, middleware.AdminAccess(), admin.ManageHd.SiteMediaProxyConfig)
			sysConfig.POST(`/media-proxy`, middleware.AdminAccess(), admin.ManageHd.UpdateSiteMediaProxy)

			sysConfig.GET(`/danmaku`, middleware.AdminAccess(), admin.ManageHd.SiteDanmakuConfig)
			sysConfig.POST(`/danmaku`, middleware.AdminAccess(), admin.ManageHd.UpdateSiteDanmaku)
			sysConfig.POST(`/danmaku/test`, middleware.AdminAccess(), admin.ManageHd.TestSiteDanmaku)

			sysConfig.GET(`/smtp`, middleware.AdminAccess(), admin.ManageHd.SiteSMTPConfig)
			sysConfig.POST(`/smtp`, middleware.AdminAccess(), admin.ManageHd.UpdateSiteSMTP)
			sysConfig.POST(`/smtp/test`, middleware.AdminAccess(), admin.ManageHd.TestSiteSMTP)

			sysConfig.GET(`/tip`, middleware.AdminAccess(), admin.ManageHd.SiteTipConfig)
			sysConfig.POST(`/tip`, middleware.AdminAccess(), admin.ManageHd.UpdateSiteTip)

			sysConfig.GET(`/notice`, middleware.AdminAccess(), admin.ManageHd.SiteNoticeConfig)
			sysConfig.POST(`/notice`, middleware.AdminAccess(), admin.ManageHd.UpdateSiteNotice)

			// 配置备份：导出/导入（需管理密码，不含影视库存与账号，仅超级管理员）
			sysConfig.POST(`/backup/export`, middleware.AdminAccess(), backup.BackupHd.ExportConfigBackup)
			sysConfig.POST(`/backup/import`, middleware.AdminAccess(), backup.BackupHd.ImportConfigBackup)
		}
		systemLog := manageRoute.Group(`/system/logs`, middleware.AdminAccess())
		{
			systemLog.GET(`/stream`, admin.SystemLogHd.Stream)
			systemLog.GET(`/delta`, admin.SystemLogHd.Delta)
		}

		integrationsRoute := manageRoute.Group(`/integrations`, middleware.AdminAccess())
		{
			integrationsRoute.GET(`/sentry`, analytics.Handler.GetSentryConfig)
			integrationsRoute.POST(`/sentry`, analytics.Handler.UpdateSentryConfig)
			integrationsRoute.POST(`/sentry/test`, analytics.Handler.TestSentryIntegration)
			integrationsRoute.GET(`/umami`, analytics.Handler.GetUmamiConfig)
			integrationsRoute.POST(`/umami`, analytics.Handler.UpdateUmamiConfig)
			integrationsRoute.POST(`/umami/test`, analytics.Handler.TestUmamiIntegration)
		}

		// 首页轮播管理：按采集站区分
		bannerRoute := manageRoute.Group(`/banners`)
		{
			bannerRoute.GET(``, banner.BannerHd.BannerList)
			bannerRoute.GET(`/progress-stream`, banner.BannerHd.BannerProgressStream)
			bannerRoute.GET(`/categories`, banner.BannerHd.BannerCategories)
			bannerRoute.GET(`/films`, banner.BannerHd.BannerFilms)
			bannerRoute.POST(``, banner.BannerHd.BannerCreate)
			bannerRoute.PUT(`/order`, banner.BannerHd.BannerOrder)
			bannerRoute.POST(`/generate`, banner.BannerHd.BannerGenerate)
			bannerRoute.PUT(`/deck`, banner.BannerHd.BannerDeck)
			bannerRoute.POST(`/sync`, banner.BannerHd.BannerSync)
			bannerRoute.PATCH(`/quick-config`, banner.BannerHd.BannerQuickConfigUpdate)
			bannerRoute.PATCH(`/:id`, banner.BannerHd.BannerUpdate)
			bannerRoute.DELETE(`/:id`, banner.BannerHd.BannerDelete)
			bannerRoute.DELETE(``, banner.BannerHd.BannerClear)
		}

		// 首页推荐管理：按采集站区分分组与影片
		recommendRoute := manageRoute.Group(`/recommends`)
		{
			recommendRoute.GET(``, recommend.RecommendHd.List)
			recommendRoute.POST(`/presets`, recommend.RecommendHd.InitPresets)
			recommendRoute.POST(`/categories/import`, recommend.RecommendHd.ImportCategories)
			recommendRoute.POST(`/groups`, recommend.RecommendHd.CreateGroup)
			recommendRoute.PATCH(`/groups/:id`, recommend.RecommendHd.UpdateGroup)
			recommendRoute.DELETE(`/groups/:id`, recommend.RecommendHd.DeleteGroup)
			recommendRoute.PUT(`/groups/order`, recommend.RecommendHd.ReorderGroups)
			recommendRoute.POST(`/groups/:id/items`, recommend.RecommendHd.AddItem)
			recommendRoute.PUT(`/groups/:id/items/order`, recommend.RecommendHd.ReorderItems)
			recommendRoute.DELETE(`/groups/:id/items`, recommend.RecommendHd.ClearGroupItems)
			recommendRoute.POST(`/groups/:id/sync`, recommend.RecommendHd.SyncGroup)
			recommendRoute.POST(`/sync-all`, recommend.RecommendHd.SyncAll)
			recommendRoute.DELETE(`/items/:itemId`, recommend.RecommendHd.DeleteItem)
			recommendRoute.POST(`/generate`, recommend.RecommendHd.Generate)
			recommendRoute.PUT(`/deck`, recommend.RecommendHd.PublishDeck)
		}

		// 映射规则管理
		mappingRoute := manageRoute.Group(`/mapping`)
		{
			mappingRoute.GET(`/group/list`, mapping.MappingHd.MappingRuleGroups)
			mappingRoute.GET(`/rule/list`, mapping.MappingHd.MappingRuleList)
			mappingRoute.GET(`/rule/context`, mapping.MappingHd.MappingRuleContext)
			mappingRoute.POST(`/rule/save`, mapping.MappingHd.MappingRuleSave)
			mappingRoute.POST(`/rule/delete`, mapping.MappingHd.MappingRuleDelete)
			mappingRoute.POST(`/rule/reload`, mapping.MappingHd.MappingRuleReload)
		}

		viewerAdmin := manageRoute.Group("/viewer", middleware.AdminAccess())
		viewerAdmin.GET("/devices/:id", user.UserHd.ManagedDevices)
		viewerAdmin.GET("/settings", user.UserHd.ViewerSettings)
		viewerAdmin.PUT("/settings", user.UserHd.SaveViewerSettings)
		viewerAdmin.GET("/invites", user.UserHd.ViewerInvites)
		viewerAdmin.POST("/invites", user.UserHd.CreateViewerInvite)
		viewerAdmin.DELETE("/invites/:id", user.UserHd.DeleteViewerInvite)
		viewerAdmin.POST("/subscriptions/:id/renew", user.UserHd.RenewSubscription)
		viewerAdmin.GET("/subscriptions/:id", user.UserHd.ViewerSubscription)
		viewerAdmin.PUT("/subscriptions/:id", user.UserHd.IssueViewerSubscription)
		viewerAdmin.DELETE("/subscriptions/:id", user.UserHd.RevokeViewerSubscription)
		viewerAdmin.GET("/subscription-requests", user.UserHd.SubscriptionRequests)
		viewerAdmin.POST("/subscription-requests/:id/review", user.UserHd.ReviewSubscriptionRequest)

		// 用户相关
		userRoute := manageRoute.Group(`/user`)
		{
			userRoute.GET(`/info`, user.UserHd.UserInfo)
			userRoute.POST(`/profile`, user.UserHd.UserProfile)
			userRoute.GET(`/list`, middleware.AdminAccess(), user.UserHd.UserListPage)
			userRoute.POST(`/save`, middleware.AdminAccess(), user.UserHd.UserSave)
			userRoute.POST(`/delete`, middleware.AdminAccess(), user.UserHd.UserDelete)
		}

		// 主站状态与切换（切换仅超管，D4；查询保持默认可写权限供只读展示）
		manageRoute.GET(`/primary`, collectctl.CollectHd.PrimaryState)
		manageRoute.PUT(`/primary`, middleware.AdminAccess(), collectctl.CollectHd.SwitchPrimary)

		// 采集相关
		collectGroup := manageRoute.Group(`/collect`)
		{
			collectGroup.GET(`/list`, collectctl.CollectHd.FilmSourceList)
			collectGroup.GET(`/progress-stream`, collectctl.CollectHd.ProgressStream)
			collectGroup.GET(`/find`, collectctl.CollectHd.FindFilmSource)
			collectGroup.POST(`/test`, collectctl.CollectHd.FilmSourceTest)
			collectGroup.POST(`/tvbox/fetch`, collectctl.CollectHd.FetchTVBoxConfig)
			collectGroup.POST(`/save`, collectctl.CollectHd.FilmSourceSave)
			collectGroup.POST(`/state`, collectctl.CollectHd.FilmSourceBatchChange)
			collectGroup.POST(`/delete`, collectctl.CollectHd.FilmSourceDelBatch)
			collectGroup.POST(`/delete/cancel`, collectctl.CollectHd.FilmSourceDelCancel)
			collectGroup.POST(`/check/all`, collectctl.CollectHd.FilmSourceCheckAll)
			collectGroup.GET(`/options`, collectctl.CollectHd.GetNormalFilmSource)
			collectGroup.POST(`/sort`, collectctl.CollectHd.FilmSourceSort)
			collectGroup.POST(`/category/sync`, collectctl.CollectHd.FilmSourceSyncCategory)
			collectGroup.POST(`/page-total`, collectctl.CollectHd.RefreshSitePageTotal)

			collectGroup.GET(`/history/list`, collectctl.CollectRecordHd.HistoryList)
			collectGroup.POST(`/history/delete`, collectctl.CollectRecordHd.HistoryDelete)
			collectGroup.POST(`/history/clear`, collectctl.CollectRecordHd.HistoryClear)
			collectGroup.POST(`/history/retry`, collectctl.CollectRecordHd.HistoryRetry)
		}

		// 定时任务相关
		collectCron := manageRoute.Group(`/cron`)
		{
			collectCron.GET(`/list`, collectctl.CronHd.FilmCronTaskList)
			collectCron.GET(`/find`, collectctl.CronHd.GetFilmCronTask)
			collectCron.POST(`/save`, collectctl.CronHd.FilmCronSave)
			collectCron.POST(`/state`, collectctl.CronHd.ChangeTaskState)
			collectCron.POST(`/run`, collectctl.CronHd.RunFilmCronTask)
		}

		// spider 数据采集
		spiderRoute := manageRoute.Group(`/spider`)
		{
			spiderRoute.POST(`/start`, collectctl.SpiderHd.StarSpider)
			spiderRoute.POST(`/stop`, collectctl.SpiderHd.StopTask)
			spiderRoute.POST(`/clear`, middleware.AdminAccess(), siteops.ResetHd.ClearAllFilm)
			spiderRoute.GET(`/clear/progress`, middleware.AdminAccess(), siteops.ResetHd.ResetProgressStream)
			spiderRoute.GET(`/clear/stats`, collectctl.SpiderHd.InventoryStats)
		}

		// filmManage 影视管理
		filmRoute := manageRoute.Group(`/film`)
		{
			filmRoute.GET(`/detail`, film.FilmHd.FilmDetail)
			filmRoute.GET(`/peer-lines`, film.FilmHd.FilmPeerLines)
			filmRoute.POST(`/save`, film.FilmHd.FilmSave)
			filmRoute.GET(`/import/preview`, middleware.AdminAccess(), film.FilmHd.FilmImportPreview)
			filmRoute.POST(`/import`, film.FilmHd.FilmImport)
			filmRoute.POST(`/import/sync`, film.FilmHd.FilmImportSync)
			filmRoute.POST(`/refresh`, film.FilmHd.FilmRefresh)
			filmRoute.GET(`/search/list`, film.FilmHd.FilmSearchPage)
			filmRoute.GET(`/search/options`, film.FilmHd.FilmSearchOptions)
			filmRoute.POST(`/delete`, film.FilmHd.FilmDelete)

			filmRoute.GET(`/class/tree`, film.FilmHd.FilmClassTree)
			filmRoute.POST(`/class/tree`, film.FilmHd.SaveFilmClassTree)
		}

		// TMDB 刮削相关
		tmdbRoute := manageRoute.Group(`/tmdb`, middleware.AdminAccess())
		{
			tmdbRoute.GET(`/config`, tmdb.TMDBHd.GetConfig)
			tmdbRoute.POST(`/config`, tmdb.TMDBHd.UpdateConfig)
			tmdbRoute.POST(`/config/test`, tmdb.TMDBHd.TestConfig)
			tmdbRoute.GET(`/search`, tmdb.TMDBHd.Search)
			tmdbRoute.POST(`/apply`, tmdb.TMDBHd.Apply)
			tmdbRoute.GET(`/prefill`, tmdb.TMDBHd.Prefill)
		}

		// 采集网络代理相关
		proxyRoute := manageRoute.Group(`/proxy`)
		{
			proxyRoute.GET(`/config`, middleware.AdminAccess(), proxy.ProxyHd.GetConfig)
			proxyRoute.POST(`/config`, middleware.AdminAccess(), proxy.ProxyHd.UpdateConfig)
			proxyRoute.POST(`/config/test`, middleware.AdminAccess(), proxy.ProxyHd.TestProxy)
		}

		// 消息通知相关
		notifyRoute := manageRoute.Group(`/notify`)
		{
			notifyRoute.GET(`/config`, middleware.AdminAccess(), notify.NotifyHd.GetConfig)
			notifyRoute.POST(`/config`, middleware.AdminAccess(), notify.NotifyHd.UpdateConfig)
			notifyRoute.POST(`/config/test`, middleware.AdminAccess(), notify.NotifyHd.TestNotify)
		}

		// TVBox / 订阅源配置（超级用户与普通用户可读写，访客仅只读）
		tvboxRoute := manageRoute.Group(`/tvbox`)
		{
			tvboxRoute.GET(`/config`, portal.TVBoxHd.GetConfig)
			tvboxRoute.POST(`/config`, portal.TVBoxHd.UpdateConfig)
		}

		// 直播 IPTV-API 与频道管理（仅管理员）
		liveRoute := manageRoute.Group(`/live`, middleware.AdminAccess())
		{
			liveRoute.GET(`/iptv-api`, live.LiveHd.GetIPTVApi)
			liveRoute.POST(`/iptv-api`, live.LiveHd.SaveIPTVApi)
			liveRoute.POST(`/iptv-api/test`, live.LiveHd.TestIPTVApi)
			liveRoute.POST(`/iptv-api/sync`, live.LiveHd.SyncIPTVApi)
			liveRoute.GET(`/channels`, live.LiveHd.ListManageChannels)
			liveRoute.PUT(`/channels/:id`, live.LiveHd.UpdateManageChannel)
			liveRoute.POST(`/channels/batch-enabled`, live.LiveHd.BatchSetChannelsEnabled)
			liveRoute.POST(`/channels/reset-customized`, live.LiveHd.ResetManageChannels)
		}

		// 文件管理
		fileRoute := manageRoute.Group(`/file`)
		{
			fileRoute.POST(`/upload`, file.FileHd.Upload)
			fileRoute.POST(`/rename`, file.FileHd.RenameFile)
			fileRoute.POST(`/delete`, file.FileHd.DelFile)
			fileRoute.GET(`/list`, file.FileHd.PhotoWall)
		}
	}

	provideRoute := api.Group(`/provide`, middleware.ProvideKeyGuard())
	{
		provideRoute.GET(`/vod`, portal.ProvideHd.HandleProvide)
		provideRoute.GET(`/tvbox`, portal.ProvideHd.HandleProvideConfig)
		// TODO(清理旧版App源): 仅为旧版客户端保留，清理清单见 portal.HandleProvideApp
		provideRoute.GET(`/app`, portal.ProvideHd.HandleProvideApp)
		provideRoute.GET(`/live`, live.LiveHd.HandleProvideLive)
		provideRoute.GET(`/live/epg.xml`, live.LiveHd.HandleProvideEpgXML)
		provideRoute.GET(`/live/epg.xml.gz`, live.LiveHd.HandleProvideEpgXML)
		provideRoute.GET(`/live/epg/diyp`, live.LiveHd.HandleProvideEpgDIYP)
	}

	return r
}

const defaultRequestBodyMaxBytes = 2 << 20 // 2MB

func isSSERoutePath(path string) bool {
	return path == "/api/manage/system/logs/stream" ||
		path == "/api/manage/collect/progress-stream" ||
		path == "/api/manage/spider/clear" ||
		path == "/api/manage/spider/clear/progress"
}

func hasDedicatedBodyLimitPath(path string) bool {
	return path == "/api/manage/file/upload" || path == "/api/manage/config/backup/import"
}

// httpPolicyMiddleware 统一设置常规路由请求体大小上限与读写超时（放行大文件上传接口与长连接 SSE）。
func httpPolicyMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if !isSSERoutePath(path) {
			readTimeout := 15 * time.Second
			if hasDedicatedBodyLimitPath(path) {
				readTimeout = 120 * time.Second
			}
			applyRequestDeadlines(c.Writer, c.Request, readTimeout, 60*time.Second)
		}
		if c.Request.Body != nil &&
			c.Request.Method != http.MethodGet &&
			c.Request.Method != http.MethodHead &&
			!hasDedicatedBodyLimitPath(path) &&
			!strings.HasPrefix(path, config.FilmPictureAccess) {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, defaultRequestBodyMaxBytes)
		}
		c.Next()
	}
}

// applyRequestDeadlines 为当前请求设置读写截止时间。
// 读截止仅用于可能继续读取请求体的请求：对于 GET 等无请求体的请求，net/http 在进入处理器前已启动后台 Read 探测断连；
// 若再设置 15 秒读截止，长耗时请求（如 26–35 秒的弹幕嗅探）会在 15 秒时触发后台 Read 超时并取消整条连接的 conn.cancelCtx，
// 导致当前请求及后续复用同一 Keep-Alive 连接的请求一进入处理器就被判为「请求已取消」。
func applyRequestDeadlines(w http.ResponseWriter, r *http.Request, readTimeout, writeTimeout time.Duration) {
	if r == nil || r.URL == nil || isSSERoutePath(r.URL.Path) {
		return
	}
	rc := http.NewResponseController(w)
	if requestCarriesBody(r) && readTimeout > 0 {
		_ = rc.SetReadDeadline(time.Now().Add(readTimeout))
	}
	if writeTimeout > 0 {
		_ = rc.SetWriteDeadline(time.Now().Add(writeTimeout))
	}
}

// requestCarriesBody 判断当前请求是否还可能继续读取请求体。
func requestCarriesBody(r *http.Request) bool {
	if r == nil || r.Body == nil || r.Body == http.NoBody {
		return false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return false
	}
	return r.ContentLength != 0
}

var (
	serverNotReady atomic.Bool
	serverStopping atomic.Bool
)

// MarkServerStarting 标记服务正处于启动初始化阶段（未就绪前由健康接口与维护中间件统一返回 503）。
func MarkServerStarting() {
	serverStopping.Store(false)
	serverNotReady.Store(true)
}

// MarkServerReady 标记服务初始化与检索索引构建完毕，正式放行业务流量。
func MarkServerReady() {
	serverStopping.Store(false)
	serverNotReady.Store(false)
}

// MarkServerStopping 标记服务正在优雅停机或重启切换中。
func MarkServerStopping() {
	serverStopping.Store(true)
}

// IsServerReady 返回服务进程是否已完成初始化且未处于停机阶段。
func IsServerReady() bool {
	return !serverNotReady.Load() && !serverStopping.Load()
}

func currentMaintenancePhase() string {
	if serverStopping.Load() {
		return "stopping"
	}
	if serverNotReady.Load() {
		return "starting"
	}
	if upgrade.CurrentUpgradePhase() == "recreating" {
		return "upgrading"
	}
	if siteops.ResetSvc.SiteMaintenanceActive() {
		return "maintenance"
	}
	return "ready"
}

func healthCheckHandler(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	phase := currentMaintenancePhase()
	if phase != "ready" {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":        1,
			"status":      "maintenance",
			"ready":       false,
			"maintenance": true,
			"phase":       phase,
			"msg":         "系统维护中，请稍后再试",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":        0,
		"status":      "ok",
		"ready":       true,
		"maintenance": false,
		"phase":       "ready",
		"msg":         "ok",
	})
}

func maintenanceGuardMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if path == "/api/health" {
			c.Next()
			return
		}
		if !IsServerReady() {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"code":  1,
				"phase": currentMaintenancePhase(),
				"msg":   "系统维护中，请稍后再试",
			})
			return
		}
		if !siteops.ResetSvc.SiteMaintenanceActive() {
			c.Next()
			return
		}
		if path == "/api/config/basic" ||
			path == "/api/manage/spider/clear" ||
			path == "/api/manage/spider/clear/progress" ||
			path == "/api/manage/spider/clear/stats" {
			c.Next()
			return
		}
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
			"code":  1,
			"phase": currentMaintenancePhase(),
			"msg":   "系统维护中，请稍后再试",
		})
	}
}
