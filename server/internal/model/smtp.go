package model

import (
	"errors"
	"net/mail"
	"strings"
)

const (
	TableSMTPConfig = "smtp_config"

	SMTPSecurityTLS      = "tls"
	SMTPSecurityStartTLS = "starttls"
	SMTPSecurityNone     = "none"
)

// SMTPConfig 邮件服务（SMTP）配置
type SMTPConfig struct {
	Enabled   bool   `json:"enabled"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Security  string `json:"security"` // tls | starttls | none
	Username  string `json:"username"`
	Password  string `json:"password,omitempty"`
	FromEmail string `json:"fromEmail"`
	FromName  string `json:"fromName"`
}

// SMTPConfigRecord SMTP 配置持久化模型（单行表）
type SMTPConfigRecord struct {
	ID        uint   `gorm:"primaryKey;autoIncrement:false"`
	Enabled   bool   `gorm:"not null;default:false"`
	Host      string `gorm:"size:255;not null;default:''"`
	Port      int    `gorm:"not null;default:465"`
	Security  string `gorm:"size:16;not null;default:'tls'"`
	Username  string `gorm:"size:255;not null;default:''"`
	Password  string `gorm:"size:512;not null;default:''"`
	FromEmail string `gorm:"size:255;not null;default:''"`
	FromName  string `gorm:"size:128;not null;default:''"`
}

func (SMTPConfigRecord) TableName() string {
	return TableSMTPConfig
}

func DefaultSMTPConfig() SMTPConfig {
	return SMTPConfig{
		Enabled:  false,
		Port:     465,
		Security: SMTPSecurityTLS,
	}
}

func NormalizeSMTPConfig(c SMTPConfig) SMTPConfig {
	c.Host = strings.TrimSpace(c.Host)
	c.Security = strings.ToLower(strings.TrimSpace(c.Security))
	if c.Security == "" {
		c.Security = SMTPSecurityTLS
	}
	if c.Port <= 0 {
		switch c.Security {
		case SMTPSecurityStartTLS:
			c.Port = 587
		case SMTPSecurityNone:
			c.Port = 25
		default:
			c.Port = 465
		}
	}
	c.Username = strings.TrimSpace(c.Username)
	c.FromEmail = strings.TrimSpace(c.FromEmail)
	c.FromName = strings.TrimSpace(c.FromName)
	return c
}

func ValidateSMTPConfig(c SMTPConfig, requireEnabledFields bool) error {
	if c.Security != SMTPSecurityTLS && c.Security != SMTPSecurityStartTLS && c.Security != SMTPSecurityNone {
		return errors.New("不支持的加密方式")
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("SMTP 端口须在 1 到 65535 之间")
	}
	if strings.ContainsAny(c.Host, "\r\n ") || strings.ContainsAny(c.FromEmail, "\r\n") || strings.ContainsAny(c.FromName, "\r\n") {
		return errors.New("SMTP 配置包含非法换行或空白字符")
	}
	if !requireEnabledFields && !c.Enabled {
		return nil
	}
	if c.Host == "" {
		return errors.New("请填写 SMTP 服务器地址")
	}
	if c.FromEmail == "" {
		return errors.New("请填写发件人邮箱")
	}
	if addr, err := mail.ParseAddress(c.FromEmail); err != nil || addr.Address != c.FromEmail {
		return errors.New("发件人邮箱格式无效")
	}
	return nil
}

func (c SMTPConfig) IsReady() bool {
	return c.Enabled && ValidateSMTPConfig(c, true) == nil
}
