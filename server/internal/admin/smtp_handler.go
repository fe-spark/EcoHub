package admin

import (
	"net/mail"
	"strings"

	"server/internal/mailer"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"

	"github.com/gin-gonic/gin"
)

type smtpConfigResponse struct {
	Enabled     bool   `json:"enabled"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Security    string `json:"security"`
	Username    string `json:"username"`
	HasPassword bool   `json:"hasPassword"`
	FromEmail   string `json:"fromEmail"`
	FromName    string `json:"fromName"`
}

func maskSMTPConfig(cfg model.SMTPConfig) smtpConfigResponse {
	return smtpConfigResponse{
		Enabled:     cfg.Enabled,
		Host:        cfg.Host,
		Port:        cfg.Port,
		Security:    cfg.Security,
		Username:    cfg.Username,
		HasPassword: cfg.Password != "",
		FromEmail:   cfg.FromEmail,
		FromName:    cfg.FromName,
	}
}

// SiteSMTPConfig 获取 SMTP 邮件服务配置（不回显密码）。
func (h *ManageHandler) SiteSMTPConfig(c *gin.Context) {
	cfg, err := repobase.GetSMTPConfig()
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(maskSMTPConfig(cfg), "邮件服务配置获取成功", c)
}

// resolveSMTPPassword 仅在连接目标与认证账号、加密方式均未变更时复用已保存密码，防止密码发送至新主机。
func resolveSMTPPassword(next, curr model.SMTPConfig) string {
	if next.Password != "" {
		return next.Password
	}
	if strings.EqualFold(next.Host, curr.Host) &&
		next.Port == curr.Port &&
		next.Username == curr.Username &&
		next.Security == curr.Security {
		return curr.Password
	}
	return ""
}

// UpdateSiteSMTP 更新 SMTP 邮件服务配置（目标未变且密码留空时保留原密码）。
func (h *ManageHandler) UpdateSiteSMTP(c *gin.Context) {
	var req model.SMTPConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	curr, err := repobase.GetSMTPConfig()
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	next := model.NormalizeSMTPConfig(req)
	next.Password = resolveSMTPPassword(next, curr)
	if err := model.ValidateSMTPConfig(next, false); err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	if err := repobase.SaveSMTPConfig(next); err != nil {
		dto.Failed("保存邮件服务配置失败: "+err.Error(), c)
		return
	}
	dto.Success(maskSMTPConfig(next), "保存成功", c)
}

// TestSiteSMTP 使用当前填写（未保存也可）或已保存的 SMTP 配置发送测试邮件。
func (h *ManageHandler) TestSiteSMTP(c *gin.Context) {
	var req struct {
		model.SMTPConfig
		To string `json:"to"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	to := strings.TrimSpace(req.To)
	if addr, err := mail.ParseAddress(to); err != nil || addr.Address != to {
		dto.Failed("请输入有效的测试收件邮箱", c)
		return
	}
	curr, err := repobase.GetSMTPConfig()
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	cfg := model.NormalizeSMTPConfig(req.SMTPConfig)
	cfg.Password = resolveSMTPPassword(cfg, curr)
	if err := model.ValidateSMTPConfig(cfg, true); err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	siteName := "EcoHub"
	if basic, err := repobase.GetSiteBasic(); err == nil && strings.TrimSpace(basic.SiteName) != "" {
		siteName = strings.TrimSpace(basic.SiteName)
	}
	if err := mailer.Send(c.Request.Context(), cfg, to, "["+siteName+"] 测试邮件", "这是一封来自 "+siteName+" 的 SMTP 测试邮件。收到此邮件说明发信配置可用。"); err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.SuccessOnlyMsg("测试邮件已发送，请查收", c)
}
