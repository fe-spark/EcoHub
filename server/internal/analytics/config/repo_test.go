package config

import (
	"testing"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/testutil"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupConfigTestDB(t *testing.T) {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.AnalyticsConfigRecord{}); err != nil {
		t.Fatal(err)
	}
	prevDB := db.Mdb
	prevCfg := CurrentConfig()
	db.Mdb = gdb
	t.Cleanup(func() {
		db.Mdb = prevDB
		SyncRuntime(prevCfg)
	})
}

func TestGetSaveAndUpdateConfig_ConsistentRowAndAtomicFields(t *testing.T) {
	setupConfigTestDB(t)

	// 故意插入两行，验证 GetConfig / SaveConfig / UpdateConfig 均操作 id ASC 首行
	if err := db.Mdb.Create(&model.AnalyticsConfigRecord{
		Payload: `{"sentry":{"enabled":true,"dsn":"https://a@sentry.example.com/1"},"umami":{"enabled":false,"host":"https://cloud.umami.is"}}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Mdb.Create(&model.AnalyticsConfigRecord{
		Payload: `{"sentry":{"enabled":false},"umami":{"enabled":true,"websiteId":"stale-row"}}`,
	}).Error; err != nil {
		t.Fatal(err)
	}

	got, err := GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Sentry.Enabled || got.Umami.WebsiteId != "" {
		t.Fatalf("expected GetConfig to read earliest row (id ASC), got %+v", got)
	}

	updated, err := UpdateConfig(func(cfg *model.AnalyticsConfig) error {
		cfg.Umami = model.UmamiConfig{Enabled: true, Host: "https://umami.example.com", WebsiteId: "site-1"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Sentry.Enabled || !updated.Umami.Enabled || updated.Umami.WebsiteId != "site-1" {
		t.Fatalf("expected UpdateConfig to preserve Sentry while updating Umami, got %+v", updated)
	}
	if !IsCollecting() {
		t.Fatal("expected SyncRuntime applied immediately after UpdateConfig")
	}

	reloaded, err := GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Sentry.Enabled || reloaded.Umami.WebsiteId != "site-1" {
		t.Fatalf("expected reloaded config to match updated earliest row, got %+v", reloaded)
	}
}
