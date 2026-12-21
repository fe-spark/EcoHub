package repobase

import (
	"encoding/json"
	"errors"
	"sync"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"

	"gorm.io/gorm/clause"
)

var smtpSaveMu sync.Mutex

// GetSMTPConfig 读取 SMTP 邮件服务配置（优先命中 Redis 缓存，未配置时缓存默认关闭配置防穿透）。
func GetSMTPConfig() (model.SMTPConfig, error) {
	return LoadCachedConfig(
		config.SMTPConfigKey,
		func(data string) (model.SMTPConfig, error) {
			var cfg model.SMTPConfig
			if err := json.Unmarshal([]byte(data), &cfg); err != nil {
				return model.SMTPConfig{}, err
			}
			return model.NormalizeSMTPConfig(cfg), nil
		},
		func() (model.SMTPConfig, string, bool, error) {
			if db.Mdb == nil {
				return model.DefaultSMTPConfig(), "", false, errors.New("数据库未连接")
			}
			var rec model.SMTPConfigRecord
			var cfg model.SMTPConfig
			if err := db.Mdb.First(&rec, 1).Error; err != nil {
				if !RecordNotFound(err) {
					return model.DefaultSMTPConfig(), "", false, err
				}
				cfg = model.DefaultSMTPConfig()
			} else {
				cfg = model.NormalizeSMTPConfig(model.SMTPConfig{
					Enabled:   rec.Enabled,
					Host:      rec.Host,
					Port:      rec.Port,
					Security:  rec.Security,
					Username:  rec.Username,
					Password:  rec.Password,
					FromEmail: rec.FromEmail,
					FromName:  rec.FromName,
				})
			}
			raw, err := json.Marshal(cfg)
			if err != nil {
				return cfg, "", false, nil
			}
			return cfg, string(raw), true, nil
		},
	)
}

// SaveSMTPConfig 保存 SMTP 邮件服务配置（单行表 ID=1）并失效缓存。
func SaveSMTPConfig(cfg model.SMTPConfig) error {
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	cfg = model.NormalizeSMTPConfig(cfg)
	smtpSaveMu.Lock()
	defer smtpSaveMu.Unlock()
	rec := model.SMTPConfigRecord{
		ID:        1,
		Enabled:   cfg.Enabled,
		Host:      cfg.Host,
		Port:      cfg.Port,
		Security:  cfg.Security,
		Username:  cfg.Username,
		Password:  cfg.Password,
		FromEmail: cfg.FromEmail,
		FromName:  cfg.FromName,
	}
	if err := db.Mdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"enabled", "host", "port", "security", "username", "password", "from_email", "from_name"}),
	}).Create(&rec).Error; err != nil {
		return err
	}
	return DropConfigCache(config.SMTPConfigKey)
}
