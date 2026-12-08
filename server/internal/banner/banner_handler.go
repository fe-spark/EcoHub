package banner

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"server/internal/httpx"
	"server/internal/model/dto"
	"server/internal/sourcecatalog"

	"github.com/gin-gonic/gin"
)

// bannerConflictCode 版本号冲突时响应体里的 code，HTTP 状态为 409。
const bannerConflictCode = http.StatusConflict

type BannerHandler struct{}

var BannerHd = new(BannerHandler)

func bannerFail(err error, c *gin.Context) {
	switch {
	case errors.Is(err, sourcecatalog.ErrPrimaryMismatch):
		dto.PrimaryMismatch(c)
	case IsBannerConflict(err):
		dto.CustomResult(http.StatusConflict, bannerConflictCode, nil, err.Error(), c)
	case IsBannerUserError(err):
		dto.Failed(err.Error(), c)
	default:
		dto.Failed("操作失败: "+err.Error(), c)
	}
}

// BannerList GET /manage/banners 获取指定采集站轮播（sourceId 为空时默认当前主站）。
func (h *BannerHandler) BannerList(c *gin.Context) {
	view, err := BannerSvc.List(c.Query("sourceId"))
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(view, "获取轮播列表成功", c)
}

// BannerCategories GET /manage/banners/categories 获取指定采集站可用于一键排片的一级分类。
func (h *BannerHandler) BannerCategories(c *gin.Context) {
	list, err := BannerSvc.Categories(c.Query("sourceId"))
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(list, "获取轮播分类成功", c)
}

// BannerFilms GET /manage/banners/films 按采集站检索可供轮播选取的影片。
func (h *BannerHandler) BannerFilms(c *gin.Context) {
	page := dto.GetPageParams(c)
	if c.Query("pageSize") == "" && c.Query("pagesize") == "" && c.Query("limit") == "" && c.Query("size") == "" {
		page.PageSize = 10
	}
	cursor, _ := strconv.ParseInt(c.DefaultQuery("cursor", "0"), 10, 64)
	list, paging, resolvedSourceID, err := BannerSvc.SearchFilmsWithCursor(
		c.Request.Context(),
		c.Query("sourceId"),
		c.Query("name"),
		cursor,
		page,
	)
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(gin.H{
		"sourceId": resolvedSourceID,
		"list":     list,
		"params": gin.H{
			"paging": paging,
		},
	}, "获取影片列表成功", c)
}

// BannerCreate POST /manage/banners 新增一行，立即生效。
func (h *BannerHandler) BannerCreate(c *gin.Context) {
	var req struct {
		SourceId string `json:"sourceId"`
		BannerFields
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	item, err := BannerSvc.Create(req.SourceId, req.BannerFields)
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(item, "添加轮播成功", c)
}

// BannerUpdate PATCH /manage/banners/:id 只改提交了的字段，立即生效。
// 空字符串清除文字/图片覆盖；score、year 填 0 等于清除覆盖、显示片库值。换片时刮削和覆盖一并清除。
func (h *BannerHandler) BannerUpdate(c *gin.Context) {
	var req BannerFields
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	item, err := BannerSvc.Update(c.Param("id"), c.Query("sourceId"), req)
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(item, "更新轮播成功", c)
}

// BannerDelete DELETE /manage/banners/:id 删除一行，立即生效。
func (h *BannerHandler) BannerDelete(c *gin.Context) {
	if err := BannerSvc.Delete(c.Param("id"), c.Query("sourceId")); err != nil {
		bannerFail(err, c)
		return
	}
	dto.SuccessOnlyMsg("删除轮播成功", c)
}

type bannerOrderReq struct {
	SourceId string   `json:"sourceId"`
	Revision string   `json:"revision"`
	Ids      []string `json:"ids"`
}

// BannerClear DELETE /manage/banners 清空指定采集站的全部轮播。
func (h *BannerHandler) BannerClear(c *gin.Context) {
	if err := BannerSvc.ClearAll(c.Query("sourceId")); err != nil {
		bannerFail(err, c)
		return
	}
	dto.SuccessOnlyMsg("轮播已清空", c)
}

// BannerOrder PUT /manage/banners/order 只提交顺序。revision 不一致返回 409。
func (h *BannerHandler) BannerOrder(c *gin.Context) {
	var req bannerOrderReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	view, err := BannerSvc.Reorder(req.SourceId, req.Revision, req.Ids)
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(view, "排序已保存", c)
}

// BannerGenerate POST /manage/banners/generate 按提交的策略和数量生成预览，不落库。
func (h *BannerHandler) BannerGenerate(c *gin.Context) {
	var req BannerGenerateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	result, err := BannerSvc.Generate(c.Request.Context(), req)
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(result, "排片完成", c)
}

type bannerDeckReq struct {
	SourceId string         `json:"sourceId"`
	Revision string         `json:"revision"`
	Items    []BannerFields `json:"items"`
	Strategy string         `json:"strategy"`
	Quotas   []BannerQuota  `json:"quotas"`
	AutoSync *bool          `json:"autoSync"`
}

// BannerDeck PUT /manage/banners/deck 发布排片，整组替换指定采集站轮播。revision 不一致返回 409。
func (h *BannerHandler) BannerDeck(c *gin.Context) {
	var req bannerDeckReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	var cfgInput *BannerQuickConfigInput
	if req.Strategy != "" || len(req.Quotas) > 0 {
		cfgInput = &BannerQuickConfigInput{
			Strategy: req.Strategy,
			Quotas:   req.Quotas,
			AutoSync: req.AutoSync,
		}
	}
	view, err := BannerSvc.PublishDeckWithConfig(req.SourceId, req.Revision, req.Items, cfgInput)
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(view, "排片已发布", c)
}

// BannerSync POST /manage/banners/sync 按已保存的排片配置立即重新排片。
func (h *BannerHandler) BannerSync(c *gin.Context) {
	var req struct {
		SourceId string `json:"sourceId"`
		Async    bool   `json:"async"`
		Reset    bool   `json:"reset"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Async {
		if err := BannerSvc.SyncSourceBannerAsyncWithReset(c.Request.Context(), req.SourceId, req.Reset); err != nil {
			bannerFail(err, c)
			return
		}
		dto.Success(gin.H{"accepted": true}, "已开始按配置重新排片", c)
		return
	}
	res, err := BannerSvc.SyncSourceBannerWithReset(c.Request.Context(), req.SourceId, req.Reset)
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(res, "已按配置重新排片", c)
}

// BannerQuickConfigUpdate PATCH /manage/banners/quick-config 保存轮播设置（支持完整设置或局部开关）。
func (h *BannerHandler) BannerQuickConfigUpdate(c *gin.Context) {
	var req struct {
		SourceId  string `json:"sourceId"`
		Rearrange *bool  `json:"rearrange"`
		BannerQuickSettingsInput
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	var (
		cfg *BannerQuickConfigView
		err error
	)
	if req.Rearrange != nil && *req.Rearrange {
		cfg, err = BannerSvc.SaveQuickSettingsAsync(c.Request.Context(), req.SourceId, req.BannerQuickSettingsInput)
	} else {
		cfg, err = BannerSvc.SaveQuickSettingsOnly(c.Request.Context(), req.SourceId, req.BannerQuickSettingsInput)
	}
	if err != nil {
		bannerFail(err, c)
		return
	}
	dto.Success(cfg, "轮播设置已保存", c)
}

// BannerProgressStream GET /manage/banners/progress-stream 推送指定采集站的轮播排片与 TMDB 刮削实时进度。
func (h *BannerHandler) BannerProgressStream(c *gin.Context) {
	src, _, _, err := resolveBannerSource(c.Query("sourceId"), false)
	if err != nil {
		if errors.Is(err, ErrBannerSourceNotFound) {
			dto.CustomResult(http.StatusNotFound, dto.FAILED, nil, err.Error(), c)
			return
		}
		dto.CustomResult(http.StatusInternalServerError, dto.FAILED, nil, err.Error(), c)
		return
	}
	stream, ok := httpx.OpenSSE(c)
	if !ok {
		return
	}
	if src == nil {
		_ = stream.SendEvent("progress", BannerTaskProgress{Phase: "idle"})
		return
	}
	sourceID := src.Id
	events := make(chan BannerTaskProgress, 16)
	unsub := WatchBannerProgress(sourceID, func(p BannerTaskProgress) {
		select {
		case events <- p:
		default:
			select {
			case <-events:
			default:
			}
			select {
			case events <- p:
			default:
			}
		}
	})
	defer unsub()

	snap := GetBannerProgress(sourceID)
	if err := stream.SendEvent("progress", snap); err != nil {
		if errors.Is(err, httpx.ErrSSEWrite) {
			return
		}
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case evt := <-events:
			if err := stream.SendEvent("progress", evt); err != nil {
				if errors.Is(err, httpx.ErrSSEWrite) {
					return
				}
			}
		case <-heartbeat.C:
			if err := stream.Comment("ping"); err != nil {
				return
			}
		}
	}
}
