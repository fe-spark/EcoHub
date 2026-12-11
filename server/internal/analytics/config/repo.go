package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	appcfg "server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/repobase"

	"gorm.io/gorm"
)

const (
	defaultSentryEnv = "production"
	defaultUmamiHost = "https://cloud.umami.is"
)

var runtimeConfig atomic.Pointer[model.AnalyticsConfig]

func init() {
	def := model.DefaultAnalyticsConfig()
	runtimeConfig.Store(&def)
}

// NormalizeConfig 规范化 Sentry 与 Umami 集成配置
func NormalizeConfig(cfg model.AnalyticsConfig) model.AnalyticsConfig {
	cfg.Sentry.DSN = strings.TrimSpace(cfg.Sentry.DSN)
	cfg.Sentry.Environment = strings.TrimSpace(cfg.Sentry.Environment)
	if cfg.Sentry.Environment == "" {
		cfg.Sentry.Environment = defaultSentryEnv
	}
	if cfg.Sentry.TracesSampleRate < 0 {
		cfg.Sentry.TracesSampleRate = 0
	} else if cfg.Sentry.TracesSampleRate > 1 {
		cfg.Sentry.TracesSampleRate = 1
	}

	cfg.Umami.WebsiteId = strings.TrimSpace(cfg.Umami.WebsiteId)
	cfg.Umami.Host = strings.TrimRight(strings.TrimSpace(cfg.Umami.Host), "/")
	if cfg.Umami.Host == "" {
		cfg.Umami.Host = defaultUmamiHost
	}
	return cfg
}

// CurrentConfig 纳秒级无锁读取当前热生效配置
func CurrentConfig() model.AnalyticsConfig {
	if ptr := runtimeConfig.Load(); ptr != nil {
		return *ptr
	}
	return model.DefaultAnalyticsConfig()
}

// SyncRuntime 将持久化配置完整同步至内存原子状态
func SyncRuntime(cfg model.AnalyticsConfig) {
	cfg = NormalizeConfig(cfg)
	runtimeConfig.Store(&cfg)
}

// IsCollecting 判断当前是否需要采集访问事件（Umami 启用且已填写 Website ID）
func IsCollecting() bool {
	curr := CurrentConfig()
	return curr.Umami.Enabled && curr.Umami.WebsiteId != ""
}

// PublicTelemetryConfig 生成下发给客户端的非敏感遥测配置
func PublicTelemetryConfig() model.TelemetryPublicConfig {
	curr := CurrentConfig()
	return model.TelemetryPublicConfig{
		AnalyticsEnabled: IsCollecting(),
		Sentry: model.SentryPublicConfig{
			Enabled:          curr.Sentry.Enabled && curr.Sentry.DSN != "",
			DSN:              curr.Sentry.DSN,
			Environment:      curr.Sentry.Environment,
			TracesSampleRate: curr.Sentry.TracesSampleRate,
		},
	}
}

// GetConfig 读取监控统计配置。优先读取 Redis 缓存；无缓存查库；无记录返回默认值。
func GetConfig() (model.AnalyticsConfig, error) {
	cfg, err := repobase.LoadCachedConfig(
		appcfg.AnalyticsConfigKey,
		decodeConfig,
		func() (model.AnalyticsConfig, string, bool, error) {
			if db.Mdb == nil {
				return model.DefaultAnalyticsConfig(), "", false, nil
			}
			var rec model.AnalyticsConfigRecord
			if err := db.Mdb.Order("id DESC").First(&rec).Error; err != nil {
				if repobase.RecordNotFound(err) {
					return model.DefaultAnalyticsConfig(), "", false, nil
				}
				return model.DefaultAnalyticsConfig(), "", false, err
			}
			cfg, err := decodeConfig(rec.Payload)
			if err != nil {
				return model.DefaultAnalyticsConfig(), "", false, err
			}
			data, err := json.Marshal(cfg)
			if err != nil {
				return model.DefaultAnalyticsConfig(), "", false, err
			}
			return cfg, string(data), true, nil
		},
	)
	if err != nil {
		return model.DefaultAnalyticsConfig(), err
	}
	return NormalizeConfig(cfg), nil
}

// SaveConfig 事务持久化配置至 MySQL，并同步清理配置缓存
func SaveConfig(cfg model.AnalyticsConfig) error {
	cfg = NormalizeConfig(cfg)
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	err = db.Mdb.Transaction(func(tx *gorm.DB) error {
		var existing model.AnalyticsConfigRecord
		findErr := tx.Order("id ASC").First(&existing).Error
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			return tx.Create(&model.AnalyticsConfigRecord{Payload: string(raw)}).Error
		}
		if findErr != nil {
			return findErr
		}
		return tx.Model(&model.AnalyticsConfigRecord{}).
			Where("id = ?", existing.ID).
			Update("payload", string(raw)).Error
	})
	if err != nil {
		return err
	}
	return repobase.DropConfigCache(appcfg.AnalyticsConfigKey)
}

// GetAndSync 读取配置并同步内存原子状态
func GetAndSync() (model.AnalyticsConfig, error) {
	cfg, err := GetConfig()
	if err != nil {
		return model.DefaultAnalyticsConfig(), err
	}
	SyncRuntime(cfg)
	return cfg, nil
}

// UpdateAndSync 更新配置并立即热生效
func UpdateAndSync(cfg model.AnalyticsConfig) error {
	cfg = NormalizeConfig(cfg)
	if err := SaveConfig(cfg); err != nil {
		return err
	}
	SyncRuntime(cfg)
	return nil
}

func decodeConfig(raw string) (model.AnalyticsConfig, error) {
	if strings.TrimSpace(raw) == "" {
		return model.DefaultAnalyticsConfig(), nil
	}
	cfg := model.DefaultAnalyticsConfig()
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return model.DefaultAnalyticsConfig(), fmt.Errorf("监控统计配置无法解析: %w", err)
	}
	return NormalizeConfig(cfg), nil
}
