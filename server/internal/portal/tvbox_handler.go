package portal

import (
	"strings"

	"server/internal/httpx"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"
	"server/internal/sourcecatalog"

	"github.com/gin-gonic/gin"
)

// TVBoxHandler 提供后台管理端 TVBox 配置读写接口
type TVBoxHandler struct{}

var TVBoxHd = new(TVBoxHandler)

type tvboxSourceOption struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	State     bool   `json:"state"`
	Format    string `json:"format"`
	Sort      int    `json:"sort"`
	IsPrimary bool   `json:"isPrimary"`
}

// GetConfig 获取指定主站（默认当前主站）的 TVBox 配置及可选采集源列表
func (h *TVBoxHandler) GetConfig(c *gin.Context) {
	primary := sourcecatalog.CurrentPrimarySource()
	primaryID := ""
	if primary != nil {
		primaryID = primary.Id
	}

	targetSourceID := strings.TrimSpace(c.Query("sourceId"))
	if targetSourceID == "" {
		targetSourceID = primaryID
	}

	cfg, err := repobase.GetTVBoxConfig(targetSourceID)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	if !httpx.IsAdminRequest(c) && len(cfg.CustomDirectSites) > 0 {
		masked := make([]model.TVBoxDirectSite, len(cfg.CustomDirectSites))
		copy(masked, cfg.CustomDirectSites)
		for i := range masked {
			masked[i].API = ""
		}
		cfg.CustomDirectSites = masked
	}

	sources, err := sourcecatalog.GetCollectSourceListDB(db.Mdb)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}

	options := make([]tvboxSourceOption, 0, len(sources))
	for _, s := range sources {
		options = append(options, tvboxSourceOption{
			ID:        s.Id,
			Name:      s.Name,
			State:     s.State,
			Format:    s.ResolveFormat(),
			Sort:      s.Sort,
			IsPrimary: primaryID != "" && s.Id == primaryID,
		})
	}

	dto.Success(gin.H{
		"primarySourceId": primaryID,
		"sourceId":        targetSourceID,
		"config":          cfg,
		"sources":         options,
	}, "获取 TVBox 配置成功", c)
}

// UpdateConfig 更新指定主站（默认当前主站）的 TVBox 配置
func (h *TVBoxHandler) UpdateConfig(c *gin.Context) {
	var req model.TVBoxConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("参数格式错误: "+err.Error(), c)
		return
	}

	targetSourceID := strings.TrimSpace(req.SourceID)
	if targetSourceID == "" {
		if primary := sourcecatalog.CurrentPrimarySource(); primary != nil {
			targetSourceID = primary.Id
		}
	}
	if targetSourceID == "" {
		dto.Failed("当前未设置主站，无法保存 TVBox 配置", c)
		return
	}
	if sourcecatalog.FindCollectSourceById(targetSourceID) == nil {
		dto.Failed("目标主站不存在", c)
		return
	}

	req.SourceID = targetSourceID
	if err := repobase.SaveTVBoxConfig(targetSourceID, req); err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(repobase.NormalizeTVBoxConfig(req), "TVBox 配置保存成功", c)
}
