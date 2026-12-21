package live

import (
	"bufio"
	"net/http"
	"strconv"
	"strings"

	"server/internal/httpx"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/utils"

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
	httpsOnly := resolveLiveHTTPSOnly(c)
	payload, err := LiveSvc.GetPublicChannelsPage(group, keyword, page, pageSize, httpsOnly)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(payload, "获取直播频道成功", c)
}

func resolveLiveHTTPSOnly(c *gin.Context) bool {
	if c == nil {
		return false
	}
	// 原生客户端不受浏览器 HTTPS 混合内容限制，不过滤明文 http:// 直播流
	if httpx.IsAppRequest(c) {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(c.Query("httpsOnly"))) {
	case "1", "true", "yes":
		return true
	case "0", "false", "no":
		return false
	}
	if c.Request == nil {
		return false
	}
	if c.Request.TLS != nil {
		return true
	}
	if utils.IsTrustedForwardedPeer(c.Request.RemoteAddr) {
		proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))
		if i := strings.IndexByte(proto, ','); i >= 0 {
			proto = strings.TrimSpace(proto[:i])
		}
		if strings.EqualFold(proto, "https") {
			return true
		}
	}
	return false
}

// HandleProvideLive 订阅接口：输出 TVBox TXT 或 M3U 格式直播源
func (h *LiveHandler) HandleProvideLive(c *gin.Context) {
	format := strings.TrimSpace(c.Query("format"))
	payload, err := LiveSvc.GetPublicChannels()
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if strings.EqualFold(format, model.LiveSourceKindM3U) {
		c.Header("Content-Type", "audio/x-mpegurl; charset=utf-8")
	} else {
		c.Header("Content-Type", "text/plain; charset=utf-8")
	}
	c.Status(http.StatusOK)
	bw := bufio.NewWriterSize(c.Writer, 32*1024)
	_ = writeProvideLivePayload(bw, payload, format)
	_ = bw.Flush()
}

// ListSources 后台获取直播源列表
func (h *LiveHandler) ListSources(c *gin.Context) {
	list, err := LiveSvc.ListSources()
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	if !httpx.IsAdminRequest(c) {
		for i := range list {
			list[i].Content = ""
			list[i].URI = ""
		}
	}
	dto.Success(list, "获取直播源成功", c)
}

// SaveSource 后台新增或更新直播源
func (h *LiveHandler) SaveSource(c *gin.Context) {
	var req model.LiveSourceSaveReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("参数格式错误: "+err.Error(), c)
		return
	}
	src, syncWarn, err := LiveSvc.SaveSource(req)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	msg := "直播源保存成功"
	if syncWarn != "" {
		msg = "直播源已保存，同步失败: " + syncWarn
	}
	dto.Success(src, msg, c)
}

// SyncSource 后台手动同步指定直播源
func (h *LiveHandler) SyncSource(c *gin.Context) {
	id, err := parseUintID(c.Param("id"))
	if err != nil {
		dto.Failed("无效的直播源 ID", c)
		return
	}
	src, err := LiveSvc.SyncSource(id)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(src, "直播源同步成功", c)
}

// SetSourceState 后台切换直播源启停
func (h *LiveHandler) SetSourceState(c *gin.Context) {
	id, err := parseUintID(c.Param("id"))
	if err != nil {
		dto.Failed("无效的直播源 ID", c)
		return
	}
	var req model.LiveSourceStateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("参数格式错误: "+err.Error(), c)
		return
	}
	if err := LiveSvc.SetSourceState(id, req.Enabled); err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.SuccessOnlyMsg("状态更新成功", c)
}

// DeleteSource 后台删除直播源
func (h *LiveHandler) DeleteSource(c *gin.Context) {
	id, err := parseUintID(c.Param("id"))
	if err != nil {
		dto.Failed("无效的直播源 ID", c)
		return
	}
	if err := LiveSvc.DeleteSource(id); err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.SuccessOnlyMsg("直播源已删除", c)
}

// ListChannels 后台查看指定直播源解析出的频道
func (h *LiveHandler) ListChannels(c *gin.Context) {
	id, err := parseUintID(c.Query("sourceId"))
	if err != nil {
		dto.Failed("无效的直播源 ID", c)
		return
	}
	keyword := c.Query("keyword")
	list, err := LiveSvc.ListSourceChannels(id, keyword)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	if !httpx.IsAdminRequest(c) {
		for i := range list {
			list[i].StreamURL = ""
		}
	}
	dto.Success(list, "获取频道列表成功", c)
}

func parseUintID(raw string) (uint, error) {
	val, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil || val == 0 {
		return 0, strconv.ErrSyntax
	}
	return uint(val), nil
}
