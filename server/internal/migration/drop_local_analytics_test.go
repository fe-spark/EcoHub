package migration

import (
	"testing"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMigrateDropLocalAnalytics(t *testing.T) {
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("failed to open test sqlite: %v", err)
	}
	if err := testDB.Exec("CREATE TABLE access_daily_stats (id integer primary key, day text)").Error; err != nil {
		t.Fatalf("create access_daily_stats: %v", err)
	}
	if err := testDB.Exec("CREATE TABLE access_daily_top (id integer primary key, day text)").Error; err != nil {
		t.Fatalf("create access_daily_top: %v", err)
	}
	if err := testDB.AutoMigrate(&model.AnalyticsConfigRecord{}); err != nil {
		t.Fatalf("migrate analytics_config_records: %v", err)
	}
	if err := testDB.Create(&model.AnalyticsConfigRecord{Payload: `{"enabled":true}`}).Error; err != nil {
		t.Fatalf("seed legacy config row: %v", err)
	}
	if err := testDB.Create(&model.AnalyticsConfigRecord{Payload: `{"sentry":{"enabled":true},"umami":{"enabled":false}}`}).Error; err != nil {
		t.Fatalf("seed current config row: %v", err)
	}

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("start miniredis: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	prevRdb := db.Rdb
	db.Rdb = rdb
	t.Cleanup(func() {
		db.Rdb = prevRdb
		_ = rdb.Close()
		mr.Close()
	})

	_ = mr.Set(config.AnalyticsConfigKey, `{"enabled":true}`)
	_ = mr.Set(config.AnalyticsKeyPrefix+"bucket:2026-12-10", "1")
	_ = mr.Set(config.AnalyticsKeyPrefix+"recent", "[]")
	_ = mr.Set(config.SiteConfigBasic, `{"siteName":"EcoHub"}`)

	if err := migrateDropLocalAnalytics(testDB); err != nil {
		t.Fatalf("migrateDropLocalAnalytics failed: %v", err)
	}

	for _, tbl := range legacyAnalyticsTables {
		if testDB.Migrator().HasTable(tbl) {
			t.Fatalf("%s should be dropped", tbl)
		}
	}

	var rows []model.AnalyticsConfigRecord
	if err := testDB.Find(&rows).Error; err != nil {
		t.Fatalf("query analytics_config_records: %v", err)
	}
	if len(rows) != 1 || rows[0].Payload != `{"sentry":{"enabled":true},"umami":{"enabled":false}}` {
		t.Fatalf("expected only current config row preserved, got %+v", rows)
	}

	for _, removedKey := range []string{
		config.AnalyticsConfigKey,
		config.AnalyticsKeyPrefix + "bucket:2026-12-10",
		config.AnalyticsKeyPrefix + "recent",
	} {
		if mr.Exists(removedKey) {
			t.Fatalf("expected redis key %s to be deleted", removedKey)
		}
	}
	if !mr.Exists(config.SiteConfigBasic) {
		t.Fatalf("expected unrelated redis key %s preserved", config.SiteConfigBasic)
	}

	// 表和缓存已清理时重复执行也保持幂等
	if err := migrateDropLocalAnalytics(testDB); err != nil {
		t.Fatalf("second run should be idempotent, got %v", err)
	}
}
