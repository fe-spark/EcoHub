package migration

import (
	"encoding/json"
	"strings"

	"server/internal/config"
	"server/internal/film/cache"
	"server/internal/infra/db"
	"server/internal/infra/syslog"
	"server/internal/model"

	"gorm.io/gorm"
)

var legacyAnalyticsTables = []string{
	"access_daily_stats",
	"access_daily_top",
}

// migrateDropLocalAnalytics 清理旧版本地访问统计遗留的表、旧格式配置记录与 Redis 统计缓存。
func migrateDropLocalAnalytics(gdb *gorm.DB) error {
	if gdb != nil {
		for _, tableName := range legacyAnalyticsTables {
			if gdb.Migrator().HasTable(tableName) {
				if err := gdb.Migrator().DropTable(tableName); err != nil {
					return err
				}
			}
		}
		if err := cleanupLegacyAnalyticsConfigRows(gdb); err != nil {
			return err
		}
	}

	if db.Rdb != nil {
		if err := db.Rdb.Unlink(db.Cxt, config.AnalyticsConfigKey).Err(); err != nil {
			syslog.Errorf("[Migration] 清理旧版监控配置缓存失败: %v", err)
		}
		cache.ClearPatterns(config.AnalyticsKeyPrefix + "*")
	}
	return nil
}

func cleanupLegacyAnalyticsConfigRows(gdb *gorm.DB) error {
	if !gdb.Migrator().HasTable(model.TableAnalyticsConfig) {
		return nil
	}
	var rows []struct {
		ID      uint
		Payload string
	}
	if err := gdb.Table(model.TableAnalyticsConfig).Select("id, payload").Find(&rows).Error; err != nil {
		return err
	}
	var legacyIDs []uint
	for _, row := range rows {
		if isLegacyAnalyticsPayload(row.Payload) {
			legacyIDs = append(legacyIDs, row.ID)
		}
	}
	if len(legacyIDs) == 0 {
		return nil
	}
	// 硬删除旧格式配置记录，避免软删除在表中继续残留脏行。
	return gdb.Table(model.TableAnalyticsConfig).Where("id IN ?", legacyIDs).Delete(nil).Error
}

func isLegacyAnalyticsPayload(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &fields); err != nil {
		return true
	}
	_, hasSentry := fields["sentry"]
	_, hasUmami := fields["umami"]
	return !hasSentry && !hasUmami
}
