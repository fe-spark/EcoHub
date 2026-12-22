package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	appcfg "server/internal/config"
	"server/internal/infra/db"
	"server/internal/infra/syslog"
	"server/internal/model"
	"server/internal/repobase"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
			if err := db.Mdb.Order("id ASC").First(&rec).Error; err != nil {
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
	_, err := persistConfig(func(curr *model.AnalyticsConfig) error {
		*curr = cfg
		return nil
	})
	return err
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

// UpdateConfig 在单事务内原子执行 读取-修改-写回，消除多模块并发更新丢失问题
func UpdateConfig(mutate func(cfg *model.AnalyticsConfig) error) (model.AnalyticsConfig, error) {
	return persistConfig(mutate)
}

func persistConfig(mutate func(cfg *model.AnalyticsConfig) error) (model.AnalyticsConfig, error) {
	if db.Mdb == nil {
		return model.DefaultAnalyticsConfig(), errors.New("数据库未连接")
	}
	var next model.AnalyticsConfig
	err := db.Mdb.Transaction(func(tx *gorm.DB) error {
		loadFirstForUpdate := func(dst *model.AnalyticsConfigRecord) error {
			q := tx.Order("id ASC")
			if tx.Dialector.Name() != "sqlite" {
				q = q.Clauses(clause.Locking{Strength: "UPDATE"})
			}
			return q.First(dst).Error
		}
		var existing model.AnalyticsConfigRecord
		findErr := loadFirstForUpdate(&existing)
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			// 空表时固定以 ID=1 占位并回查加锁，避免并发首次保存插入多行或丢更新
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).
				Create(&model.AnalyticsConfigRecord{Model: gorm.Model{ID: 1}}).Error; err != nil {
				return err
			}
			findErr = loadFirstForUpdate(&existing)
		}
		if findErr != nil {
			return findErr
		}
		curr, err := decodeConfig(existing.Payload)
		if err != nil {
			return err
		}
		if err := mutate(&curr); err != nil {
			return err
		}
		curr = NormalizeConfig(curr)
		raw, err := json.Marshal(curr)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.AnalyticsConfigRecord{}).
			Where("id = ?", existing.ID).
			Update("payload", string(raw)).Error; err != nil {
			return err
		}
		next = curr
		return nil
	})
	if err != nil {
		return model.DefaultAnalyticsConfig(), err
	}
	// 事务已提交，优先刷新本进程原子状态，避免 Redis 抖动导致内存与数据库分裂
	SyncRuntime(next)
	if err := repobase.DropConfigCache(appcfg.AnalyticsConfigKey); err != nil {
		syslog.Warnf("[Analytics] 清理配置缓存失败: %v", err)
	}
	return next, nil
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
