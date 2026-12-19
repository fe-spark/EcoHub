package user

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm/clause"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"
)

func (h *UserHandler) RegistrationMode(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	h.ViewerSettings(c)
}

func (h *UserHandler) ViewerSettings(c *gin.Context) {
	settings, err := getViewerSettings(db.Mdb.WithContext(c.Request.Context()))
	if err != nil {
		dto.Failed("无法读取注册设置", c)
		return
	}
	smtpCfg, smtpErr := repobase.GetSMTPConfig()
	emailReady := smtpErr == nil && smtpCfg.IsReady()
	dto.Success(gin.H{
		"registrationMode":          settings.RegistrationMode,
		"emailVerificationRequired": true,
		"emailReady":                emailReady,
	}, "获取成功", c)
}

func (h *UserHandler) SaveViewerSettings(c *gin.Context) {
	var req model.ViewerSettings
	if c.ShouldBindJSON(&req) != nil {
		dto.Failed("注册模式无效", c)
		return
	}
	switch req.RegistrationMode {
	case registrationClosed, registrationPublic, registrationInvite:
	default:
		dto.Failed("注册模式无效", c)
		return
	}
	req.ID = 1
	if err := db.Mdb.WithContext(c.Request.Context()).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"registration_mode"}),
	}).Create(&req).Error; err != nil {
		dto.Failed("无法保存注册设置", c)
		return
	}
	dto.SuccessOnlyMsg("已保存", c)
}
