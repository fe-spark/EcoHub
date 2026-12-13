package user

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"time"
)

func (h *UserHandler) ViewerInvites(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var list []model.ViewerInvite
	page := dto.GetPageParams(c)
	size := min(100, max(1, page.PageSize))
	conn := db.Mdb.WithContext(c.Request.Context())
	var total int64
	if err := conn.Model(&model.ViewerInvite{}).Count(&total).Error; err != nil {
		dto.Failed("无法读取邀请码", c)
		return
	}
	if err := conn.Order("id DESC").Offset((min(1000000, max(1, page.Current)) - 1) * size).Limit(size).Find(&list).Error; err != nil {
		dto.Failed("无法读取邀请码", c)
		return
	}
	type item struct {
		model.ViewerInvite
		Masked  string `json:"masked"`
		CanCopy bool   `json:"canCopy"`
		Status  string `json:"status"`
	}
	items := make([]item, 0, len(list))
	now := time.Now()
	for _, invite := range list {
		status, code := viewerInviteAvailability(invite, now)
		masked := ""
		if len(code) == 8 {
			masked = code[:2] + "••••" + code[6:]
		}
		items = append(items, item{ViewerInvite: invite, Masked: masked, CanCopy: code != "", Status: status})
	}
	dto.Success(gin.H{"list": items, "total": total}, "获取成功", c)
}

func (h *UserHandler) CreateViewerInvite(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		MaxUses   int        `json:"maxUses"`
		ExpiresAt *time.Time `json:"expiresAt"`
	}
	if c.ShouldBindJSON(&req) != nil || req.MaxUses < 1 || req.MaxUses > 1000 ||
		(req.ExpiresAt != nil && !req.ExpiresAt.After(time.Now())) {
		dto.Failed("使用次数或有效期无效", c)
		return
	}
	type result struct {
		model.ViewerInvite
		Code string `json:"code"`
	}
	conn := db.Mdb.WithContext(c.Request.Context())
	for range 5 {
		invite, code, err := newViewerInvite(req.MaxUses, req.ExpiresAt)
		if err != nil {
			dto.Failed("无法生成邀请码", c)
			return
		}
		insert := conn.Clauses(clause.OnConflict{DoNothing: true}).Create(&invite)
		if insert.Error != nil {
			dto.Failed("无法保存邀请码", c)
			return
		}
		if insert.RowsAffected == 1 {
			dto.Success(result{ViewerInvite: invite, Code: code}, "生成成功", c)
			return
		}
	}
	dto.Failed("无法生成邀请码，请重试", c)
}

func (h *UserHandler) ViewerInviteCode(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, ok := positiveID(c.Param("id"))
	if !ok {
		dto.Failed("邀请码编号无效", c)
		return
	}
	var invite model.ViewerInvite
	if err := db.Mdb.WithContext(c.Request.Context()).First(&invite, id).Error; err != nil {
		dto.Failed("无法读取邀请码", c)
		return
	}
	status, code := viewerInviteAvailability(invite, time.Now())
	if status != "active" {
		dto.Failed("邀请码已失效，请使用其他邀请码", c)
		return
	}
	if code == "" {
		dto.Failed("旧版邀请码无法重新复制，请生成新码", c)
		return
	}
	dto.Success(gin.H{"code": code}, "获取成功", c)
}

func (h *UserHandler) DeleteViewerInvite(c *gin.Context) {
	id, ok := positiveID(c.Param("id"))
	if !ok {
		dto.Failed("邀请码编号无效", c)
		return
	}
	if err := db.Mdb.WithContext(c.Request.Context()).Delete(&model.ViewerInvite{}, id).Error; err != nil {
		dto.Failed("无法删除邀请码", c)
		return
	}
	dto.SuccessOnlyMsg("已删除", c)
}
