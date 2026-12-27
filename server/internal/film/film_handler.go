package film

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/sourcecatalog"

	"github.com/gin-gonic/gin"
)

type FilmHandler struct{}

var FilmHd = new(FilmHandler)

// FilmSearchPage 获取影视分页数据（D3：读请求忽略 sourceId，固定当前主站）
func (h *FilmHandler) FilmSearchPage(c *gin.Context) {
	var s = model.SearchVo{Paging: &dto.Page{}}
	var err error

	s.Name = c.DefaultQuery("name", "")
	s.Pid, err = strconv.ParseInt(c.DefaultQuery("pid", "0"), 10, 64)
	if err != nil {
		dto.Failed("影片分页数据获取失败, 请求参数异常", c)
		return
	}
	s.Cid, err = strconv.ParseInt(c.DefaultQuery("cid", "0"), 10, 64)
	if err != nil {
		dto.Failed("影片分页数据获取失败, 请求参数异常", c)
		return
	}
	s.Plot = c.DefaultQuery("plot", "")
	s.Area = c.DefaultQuery("area", "")
	s.Language = c.DefaultQuery("language", "")
	year := c.DefaultQuery("year", "")
	if year == "" {
		s.Year = 0
	} else {
		s.Year, err = strconv.ParseInt(year, 10, 64)
		if err != nil {
			dto.Failed("影片分页数据获取失败, 请求参数异常", c)
			return
		}
	}

	begin := c.DefaultQuery("beginTime", "")
	if begin == "" {
		s.BeginTime = 0
	} else {
		beginTime, e := time.ParseInLocation(time.DateTime, begin, time.Local)
		if e != nil {
			dto.Failed("影片分页数据获取失败, 请求参数异常", c)
			return
		}
		s.BeginTime = beginTime.Unix()
	}
	end := c.DefaultQuery("endTime", "")
	if end == "" {
		s.EndTime = 0
	} else {
		endTime, e := time.ParseInLocation(time.DateTime, end, time.Local)
		if e != nil {
			dto.Failed("影片分页数据获取失败, 请求参数异常", c)
			return
		}
		s.EndTime = endTime.Unix()
	}

	s.Paging = dto.GetPageParams(c)
	// D3：读请求忽略 sourceId，固定当前主站并在响应中回显
	if primary := sourcecatalog.CurrentPrimarySource(); primary != nil {
		s.SourceId = primary.Id
	} else {
		s.SourceId = ""
	}
	sl, err := FilmSvc.GetFilmPage(&s)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	indexing, indexingProgress := FilmSvc.SearchIndexState()
	dto.Success(gin.H{
		"params":           s,
		"primarySourceId":  s.SourceId,
		"list":             sl,
		"indexing":         indexing,
		"indexingProgress": indexingProgress,
	}, "影片分页信息获取成功", c)
}

// FilmSearchOptions 获取影片检索筛选项（固定主站，忽略 sourceId，D3）
func (h *FilmHandler) FilmSearchOptions(c *gin.Context) {
	options, err := FilmSvc.GetSearchOptions()
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(options, "影片检索筛选项获取成功", c)
}

// FilmDetail 后台编辑影片详情接口（不受前台分类隐藏状态拦截）
func (h *FilmHandler) FilmDetail(c *gin.Context) {
	id, err := strconv.Atoi(c.DefaultQuery("id", "0"))
	if err != nil || id <= 0 {
		dto.Failed("请求参数异常", c)
		return
	}
	detail, isManualFilm, err := FilmSvc.GetStoredFilmDetail(id)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(gin.H{"detail": detail, "isManualFilm": isManualFilm}, "影片详情获取成功", c)
}

// FilmSave 保存影片信息（支持手动添加或编辑更新）
func (h *FilmHandler) FilmSave(c *gin.Context) {
	var fd = model.FilmDetailVo{}
	if err := c.ShouldBindJSON(&fd); err != nil {
		dto.Failed("影片保存失败, 影片参数提交异常", c)
		return
	}

	mid, err := FilmSvc.SaveFilmDetailWithResult(fd)
	if err != nil {
		if errors.Is(err, sourcecatalog.ErrPrimaryMismatch) {
			dto.PrimaryMismatch(c)
			return
		}
		dto.Failed(fmt.Sprint("影片保存失败, 影片信息保存错误: ", err.Error()), c)
		return
	}
	dto.Success(gin.H{"mid": mid}, "影片信息已保存", c)
}

// FilmImportPreview GET /manage/film/import/preview 单站只读预览跨站影片资料、线路与目标站查重。
func (h *FilmHandler) FilmImportPreview(c *gin.Context) {
	sourceID := strings.TrimSpace(c.Query("sourceId"))
	mid, err := strconv.ParseInt(strings.TrimSpace(c.Query("mid")), 10, 64)
	if err != nil || mid <= 0 || sourceID == "" {
		dto.Failed("请求参数异常", c)
		return
	}
	res, err := FilmSvc.PreviewFilmImport(c.Request.Context(), sourceID, mid, c.Query("targetSourceId"))
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(res, "获取跨站影片预览成功", c)
}

// FilmPeerLines GET /manage/film/peer-lines 按当前表单字段只读预览跨站聚合线路。
func (h *FilmHandler) FilmPeerLines(c *gin.Context) {
	mid, _ := strconv.ParseInt(strings.TrimSpace(c.Query("mid")), 10, 64)
	importSourceMid, _ := strconv.ParseInt(strings.TrimSpace(c.Query("importSourceMid")), 10, 64)
	dbID, _ := strconv.ParseInt(strings.TrimSpace(c.Query("dbId")), 10, 64)
	pid, _ := strconv.ParseInt(strings.TrimSpace(c.Query("pid")), 10, 64)
	lines, err := PreviewPeerPlayLines(PeerPlayLinesReq{
		Mid:             mid,
		SourceId:        strings.TrimSpace(c.Query("sourceId")),
		ImportSourceId:  strings.TrimSpace(c.Query("importSourceId")),
		ImportSourceMid: importSourceMid,
		DbId:            dbID,
		Name:            strings.TrimSpace(c.Query("name")),
		Pid:             pid,
		CName:           strings.TrimSpace(c.Query("cName")),
	})
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(lines, "获取聚合线路预览成功", c)
}

// FilmImport POST /manage/film/import 将其他采集站影片导入当前主站。
func (h *FilmHandler) FilmImport(c *gin.Context) {
	var req FilmImportReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	res, err := FilmSvc.ImportFilm(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, sourcecatalog.ErrPrimaryMismatch) {
			dto.PrimaryMismatch(c)
			return
		}
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(res, "跨站导入成功", c)
}

// FilmImportSync POST /manage/film/import/sync 从来源采集站手动同步最新播放线路到跨站导入的主站影片。
func (h *FilmHandler) FilmImportSync(c *gin.Context) {
	var req FilmImportSyncReq
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	res, err := FilmSvc.SyncImportedFilm(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, sourcecatalog.ErrPrimaryMismatch) {
			dto.PrimaryMismatch(c)
			return
		}
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(res, "同步来源站线路成功", c)
}

// FilmDelete 删除影片检索信息（兼容单个与批量）
func (h *FilmHandler) FilmDelete(c *gin.Context) {
	var req struct {
		Ids      []int64 `json:"ids"`
		SourceId string  `json:"sourceId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数格式异常", c)
		return
	}
	if len(req.Ids) == 0 {
		dto.Failed("缺少影片 ID", c)
		return
	}

	if err := FilmSvc.DeletePrimaryFilms(req.Ids, req.SourceId); err != nil {
		if errors.Is(err, sourcecatalog.ErrPrimaryMismatch) {
			dto.PrimaryMismatch(c)
			return
		}
		dto.Failed("删除失败: "+err.Error(), c)
		return
	}
	dto.SuccessOnlyMsg("影片删除成功", c)
}

// ----------------------------------------------------影片分类处理----------------------------------------------------

// FilmClassTree 获取指定采集站的影片分类树；sourceId 为空时默认当前主站。scoped=1 时同时返回采集站选项。
func (h *FilmHandler) FilmClassTree(c *gin.Context) {
	view, err := FilmSvc.GetClassTreeScope(c.Query("sourceId"))
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	c.Header("X-Primary-Source-ID", view.PrimarySourceId)
	if c.Query("scoped") != "1" {
		dto.Success(view.Tree, "影片分类信息获取成功", c)
		return
	}
	sources := make([]gin.H, 0, len(view.Sources))
	for _, source := range view.Sources {
		sources = append(sources, gin.H{"id": source.Id, "name": source.Name, "state": source.State})
	}
	dto.Success(gin.H{
		"id":              view.Tree.Id,
		"pid":             view.Tree.Pid,
		"name":            view.Tree.Name,
		"show":            view.Tree.Show,
		"children":        view.Tree.Children,
		"sources":         sources,
		"defaultSourceId": view.DefaultSourceId,
		"currentSourceId": view.CurrentSourceId,
		"primarySourceId": view.PrimarySourceId,
	}, "影片分类信息获取成功", c)
}

// FilmRefresh 批量重新采集指定影片
func (h *FilmHandler) FilmRefresh(c *gin.Context) {
	var req struct {
		Ids      []int64 `json:"ids"`
		SourceId string  `json:"sourceId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数格式异常", c)
		return
	}
	cleanIds := make([]int64, 0, len(req.Ids))
	seenIds := make(map[int64]struct{}, len(req.Ids))
	for _, id := range req.Ids {
		if id <= 0 {
			continue
		}
		if _, ok := seenIds[id]; ok {
			continue
		}
		seenIds[id] = struct{}{}
		cleanIds = append(cleanIds, id)
	}
	if len(cleanIds) == 0 {
		dto.Failed("缺少影片 ID", c)
		return
	}
	refreshedCount, skippedCount, err := FilmSvc.RefreshPrimaryFilmsWithFilter(cleanIds, req.SourceId)
	if err != nil {
		if errors.Is(err, sourcecatalog.ErrPrimaryMismatch) {
			dto.PrimaryMismatch(c)
			return
		}
		dto.Failed(err.Error(), c)
		return
	}
	if skippedCount > 0 {
		dto.SuccessOnlyMsg(fmt.Sprintf("已开启 %d 部更新（跳过 %d 部无来源）", refreshedCount, skippedCount), c)
		return
	}
	dto.SuccessOnlyMsg("更新任务已开启", c)
}

func (h *FilmHandler) SaveFilmClassTree(c *gin.Context) {
	var req struct {
		Children []*model.CategoryTree `json:"children"`
		SourceId string                `json:"sourceId"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("保存失败, 请求参数异常", c)
		return
	}
	if len(req.Children) == 0 {
		dto.Failed("保存失败, 分类结构不能为空", c)
		return
	}
	if err := FilmSvc.SaveSourceClassTree(req.SourceId, req.Children); err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.SuccessOnlyMsg("分类变更已保存", c)
}
