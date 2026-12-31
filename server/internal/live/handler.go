package live

import (
	"bufio"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"server/internal/httpx"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"

	"github.com/gin-gonic/gin"
)

type LiveHandler struct{}

var LiveHd = new(LiveHandler)

// GetPublicChannels 前台分页获取聚合直播频道列表
func (h *LiveHandler) GetPublicChannels(c *gin.Context) {
	group := c.Query("group")
	keyword := c.Query("keyword")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", strconv.Itoa(defaultLivePageSize)))
	proxyHTTP := false
	if baseURL, err := httpx.ResolveRequestBaseURL(c); err == nil {
		proxyHTTP = strings.HasPrefix(strings.ToLower(baseURL), "https://")
	}
	payload, err := LiveSvc.GetPublicChannelsPage(group, keyword, page, pageSize, proxyHTTP)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(payload, "获取直播频道成功", c)
}

// GetPublicEpgNow 前台批量获取当前在播与下一节目
func (h *LiveHandler) GetPublicEpgNow(c *gin.Context) {
	rawKeys := strings.TrimSpace(c.Query("keys"))
	if rawKeys == "" {
		dto.Success(map[string]model.LiveEpgNowVO{}, "获取节目单成功", c)
		return
	}
	dto.Success(LiveSvc.GetEpgNow(strings.Split(rawKeys, ",")), "获取节目单成功", c)
}

// GetPublicChannelEpg 前台获取单频道指定日期完整节目单
func (h *LiveHandler) GetPublicChannelEpg(c *gin.Context) {
	key := strings.TrimSpace(c.Query("key"))
	if key == "" {
		dto.Failed("缺少频道标识", c)
		return
	}
	dateStr := strings.TrimSpace(c.Query("date"))
	dto.Success(LiveSvc.GetChannelEpg(key, dateStr), "获取节目单成功", c)
}

// ServeProxiedLogo 受控白名单台标反代
func (h *LiveHandler) ServeProxiedLogo(c *gin.Context) {
	hash := strings.TrimSpace(c.Param("hash"))
	if hash == "" {
		c.Status(http.StatusNotFound)
		return
	}
	data, ct, err := LiveSvc.FetchProxiedLogo(hash)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	// 显式覆写缓存策略（即使 HlsCleanGuard 对 s_ 密钥写入了 no-store，也允许客户端私有缓存静态台标）
	if basic, cfgErr := repobase.GetSiteBasic(); cfgErr == nil && basic.PrivateAccess {
		c.Header("Cache-Control", "private, max-age=3600")
	} else {
		c.Header("Cache-Control", "public, max-age=86400")
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Data(http.StatusOK, ct, data)
}

func resolvePublicBaseURL(c *gin.Context) string {
	if basic, err := repobase.GetSiteBasic(); err == nil {
		if siteURL := strings.TrimRight(strings.TrimSpace(basic.SiteURL), "/"); siteURL != "" {
			return siteURL
		}
	}
	baseURL, err := httpx.ResolveRequestBaseURL(c)
	if err != nil {
		return ""
	}
	return baseURL
}

// HandleProvideLive 订阅接口：输出 TXT 或增强 M3U 格式直播源（自动注入 x-tvg-url）
func (h *LiveHandler) HandleProvideLive(c *gin.Context) {
	format := strings.TrimSpace(c.Query("format"))
	group := strings.TrimSpace(c.Query("group"))
	payload, err := LiveSvc.GetPublicChannels()
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	payload = filterPayloadForProvide(payload, group)
	baseURL := resolvePublicBaseURL(c)
	provideKey := strings.TrimSpace(c.Query("key"))
	epgURL := ""
	if strings.EqualFold(format, model.LiveSourceKindM3U) && baseURL != "" && LiveSvc.HasEpgData() {
		epgURL = baseURL + "/api/provide/live/epg.xml"
		if provideKey != "" {
			epgURL += "?key=" + url.QueryEscape(provideKey)
		}
	}
	if strings.EqualFold(format, model.LiveSourceKindM3U) {
		c.Header("Content-Type", "audio/x-mpegurl; charset=utf-8")
	} else {
		c.Header("Content-Type", "text/plain; charset=utf-8")
	}
	c.Status(http.StatusOK)
	bw := bufio.NewWriterSize(c.Writer, 32*1024)
	_ = writeProvideLivePayload(bw, payload, format, baseURL, epgURL, provideKey)
	_ = bw.Flush()
}

// HandleProvideEpgXML 导出标准 XMLTV 节目单（支持 gzip=1 或 .gz 后缀直接透传压缩缓存）
func (h *LiveHandler) HandleProvideEpgXML(c *gin.Context) {
	if basic, cfgErr := repobase.GetSiteBasic(); cfgErr == nil && basic.PrivateAccess {
		c.Header("Cache-Control", "private, max-age=1800")
	} else {
		c.Header("Cache-Control", "public, max-age=1800")
	}
	wantGz := c.Query("gzip") == "1" || strings.HasSuffix(strings.ToLower(c.Request.URL.Path), ".gz")
	if wantGz {
		gzData, err := LiveSvc.BuildEpgXMLGzip()
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.Data(http.StatusOK, "application/gzip", gzData)
		return
	}
	data, err := LiveSvc.BuildEpgXML()
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	c.Data(http.StatusOK, "application/xml; charset=utf-8", data)
}

// HandleProvideEpgDIYP 导出 TVBox / 影视仓 DIYP 协议 EPG JSON
func (h *LiveHandler) HandleProvideEpgDIYP(c *gin.Context) {
	ch := c.Query("ch")
	dateStr := c.Query("date")
	c.JSON(http.StatusOK, LiveSvc.BuildEpgDIYP(ch, dateStr))
}

// GetIPTVApi 后台获取服务集成中的 IPTV-API 配置与同步状态
func (h *LiveHandler) GetIPTVApi(c *gin.Context) {
	cfg, err := LiveSvc.GetIPTVApiConfig()
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(cfg, "获取 IPTV-API 配置成功", c)
}

// SaveIPTVApi 后台保存服务集成中的 IPTV-API 配置
func (h *LiveHandler) SaveIPTVApi(c *gin.Context) {
	var req model.LiveIPTVApiConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("参数格式错误: "+err.Error(), c)
		return
	}
	saved, syncWarn, didSync, err := LiveSvc.SaveIPTVApiConfig(req)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	msg := "配置已保存"
	if syncWarn != "" {
		saved.SyncWarning = syncWarn
		msg = "配置已保存，同步失败: " + syncWarn
	} else if didSync {
		msg = fmt.Sprintf("配置已保存 · 已同步 %d 条频道 · %d 条 EPG", saved.ChannelCount, saved.EpgCount)
	}
	dto.Success(saved, msg, c)
}

// TestIPTVApi 后台测试 IPTV-API 服务连通性
func (h *LiveHandler) TestIPTVApi(c *gin.Context) {
	var req model.LiveIPTVApiConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("参数格式错误: "+err.Error(), c)
		return
	}
	res, err := LiveSvc.TestIPTVApi(req)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(res, "连通性测试成功", c)
}

// SyncIPTVApi 后台立即同步 IPTV-API 频道与节目单
func (h *LiveHandler) SyncIPTVApi(c *gin.Context) {
	synced, epgWarn, err := LiveSvc.SyncIPTVApi()
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	cfg := sourceToIPTVApiConfig(synced)
	msg := fmt.Sprintf("同步完成 · %d 条频道 · %d 条 EPG", cfg.ChannelCount, cfg.EpgCount)
	if epgWarn != "" {
		msg = fmt.Sprintf("同步完成（%d 条频道），%s", cfg.ChannelCount, epgWarn)
	}
	dto.Success(cfg, msg, c)
}

// ListManageChannels 后台分页查询直播频道线路列表
func (h *LiveHandler) ListManageChannels(c *gin.Context) {
	group := c.Query("group")
	keyword := c.Query("keyword")
	enabled := c.Query("enabled")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", strconv.Itoa(defaultManageLivePageSize)))
	payload, err := LiveSvc.ListManageChannels(group, keyword, enabled, page, pageSize)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(payload, "获取频道列表成功", c)
}

// UpdateManageChannel 后台编辑单条直播频道线路
func (h *LiveHandler) UpdateManageChannel(c *gin.Context) {
	idVal, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || idVal == 0 {
		dto.Failed("无效的线路 ID", c)
		return
	}
	var req model.LiveChannelUpdateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("参数格式错误: "+err.Error(), c)
		return
	}
	updated, err := LiveSvc.UpdateManageChannel(uint(idVal), req)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(updated, "已保存", c)
}

// BatchSetChannelsEnabled 后台批量启停直播频道线路
func (h *LiveHandler) BatchSetChannelsEnabled(c *gin.Context) {
	var req model.LiveChannelBatchEnabledReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("参数格式错误: "+err.Error(), c)
		return
	}
	affected, err := LiveSvc.BatchSetChannelsEnabled(req)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(gin.H{"affected": affected}, fmt.Sprintf("已更新 %d 条线路", affected), c)
}

// ResetManageChannels 后台恢复频道或线路为同步默认配置
func (h *LiveHandler) ResetManageChannels(c *gin.Context) {
	var req model.LiveChannelResetReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("参数格式错误: "+err.Error(), c)
		return
	}
	affected, syncWarn, err := LiveSvc.ResetChannelsCustomized(req)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	msg := "已还原"
	if syncWarn != "" {
		msg = "同步失败: " + syncWarn
	}
	dto.Success(gin.H{"affected": affected, "syncWarning": syncWarn}, msg, c)
}
