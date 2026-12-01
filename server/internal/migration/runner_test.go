package migration

import (
	"testing"

	"server/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRunAutoMigrations_EmptyBaselineIdempotent(t *testing.T) {
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("failed to open test sqlite: %v", err)
	}
	if err := testDB.AutoMigrate(&model.SchemaMigration{}); err != nil {
		t.Fatalf("AutoMigrate failed: %v", err)
	}

	if err := RunAutoMigrations(testDB); err != nil {
		t.Fatalf("first run failed: %v", err)
	}
	var count int64
	if err := testDB.Model(&model.SchemaMigration{}).Count(&count).Error; err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if count != int64(len(migrations)) {
		t.Fatalf("expected %d migrations, got %d", len(migrations), count)
	}

	var row model.SchemaMigration
	if err := testDB.First(&row).Error; err != nil {
		t.Fatalf("load baseline: %v", err)
	}
	if row.Version != "20261009_baseline" || row.Name != "当前版本基线，无结构变更" {
		t.Fatalf("unexpected baseline %+v", row)
	}

	if err := RunAutoMigrations(testDB); err != nil {
		t.Fatalf("second run failed: %v", err)
	}
	var countAfter int64
	if err := testDB.Model(&model.SchemaMigration{}).Count(&countAfter).Error; err != nil {
		t.Fatalf("count after second run: %v", err)
	}
	if countAfter != int64(len(migrations)) {
		t.Fatalf("expected count to stay %d, got %d", len(migrations), countAfter)
	}
}

func TestRunAutoMigrations_NilDB(t *testing.T) {
	if err := RunAutoMigrations(nil); err != nil {
		t.Fatalf("nil db should be a no-op, got %v", err)
	}
}

func TestRunAutoMigrations_AllTablesCreatedAndCollectRecordResetWorks(t *testing.T) {
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := RunAutoMigrations(testDB); err != nil {
		t.Fatalf("RunAutoMigrations failed: %v", err)
	}
	for _, tbl := range []any{&model.MappingRule{}, &model.CollectRecord{}, &model.FilmIndex{}} {
		if !testDB.Migrator().HasTable(tbl) {
			t.Fatalf("expected table for %T to be created", tbl)
		}
	}
	if testDB.Migrator().HasTable("collect_record_films") {
		t.Fatal("collect_record_films table should be dropped by latest migration")
	}
}

func TestRunAutoMigrations_RebuildsLegacyTVBoxConfigTable(t *testing.T) {
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// 模拟旧全局版 tvbox_config（带自增 id 且有多行重复空 source_id）
	if err := testDB.Exec(`CREATE TABLE tvbox_config (id INTEGER PRIMARY KEY AUTOINCREMENT, payload TEXT)`).Error; err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	if err := testDB.Exec(`INSERT INTO tvbox_config (payload) VALUES ('{}'), ('{}')`).Error; err != nil {
		t.Fatalf("insert legacy rows: %v", err)
	}

	if err := RunAutoMigrations(testDB); err != nil {
		t.Fatalf("RunAutoMigrations failed: %v", err)
	}
	if testDB.Migrator().HasColumn(&model.TVBoxConfigRecord{}, "id") {
		t.Fatal("legacy id column should be dropped")
	}
	if !testDB.Migrator().HasColumn(&model.TVBoxConfigRecord{}, "source_id") {
		t.Fatal("source_id primary key column should exist")
	}
	if err := testDB.AutoMigrate(&model.TVBoxConfigRecord{}); err != nil {
		t.Fatalf("post-migration AutoMigrate failed: %v", err)
	}
}
