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

func TestRunAutoMigrations_RebuildsLegacyLiveTables(t *testing.T) {
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// 模拟主分支旧表结构（含废弃列 content/use_proxy，缺少 managed_key/merge_key）
	if err := testDB.Exec(`CREATE TABLE live_sources (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, kind TEXT, uri TEXT, content TEXT, use_proxy INTEGER, enabled INTEGER)`).Error; err != nil {
		t.Fatalf("create legacy live_sources: %v", err)
	}
	if err := testDB.Exec(`CREATE TABLE live_channels (id INTEGER PRIMARY KEY AUTOINCREMENT, source_id INTEGER, group_name TEXT, name TEXT, norm_name TEXT, stream_url TEXT, enabled INTEGER)`).Error; err != nil {
		t.Fatalf("create legacy live_channels: %v", err)
	}
	if err := testDB.Exec(`INSERT INTO live_sources (name, kind, uri, content, use_proxy, enabled) VALUES ('旧源', 'manual', '', 'CCTV1,http://a', 1, 1)`).Error; err != nil {
		t.Fatalf("insert legacy live_source: %v", err)
	}
	if err := testDB.Exec(`INSERT INTO live_channels (source_id, group_name, name, norm_name, stream_url, enabled) VALUES (1, '央视', 'CCTV1', 'CCTV1', 'http://a', 1)`).Error; err != nil {
		t.Fatalf("insert legacy live_channel: %v", err)
	}

	if err := RunAutoMigrations(testDB); err != nil {
		t.Fatalf("RunAutoMigrations failed: %v", err)
	}
	if testDB.Migrator().HasColumn(&model.LiveSource{}, "content") || testDB.Migrator().HasColumn(&model.LiveSource{}, "use_proxy") {
		t.Fatal("legacy live_sources columns content/use_proxy should be dropped")
	}
	if !testDB.Migrator().HasColumn(&model.LiveSource{}, "managed_key") || !testDB.Migrator().HasColumn(&model.LiveChannel{}, "merge_key") {
		t.Fatal("new live columns managed_key/merge_key should exist")
	}
	var srcCount, chCount int64
	if err := testDB.Model(&model.LiveSource{}).Count(&srcCount).Error; err != nil || srcCount != 0 {
		t.Fatalf("expected legacy live_sources cleared, got count=%d err=%v", srcCount, err)
	}
	if err := testDB.Model(&model.LiveChannel{}).Count(&chCount).Error; err != nil || chCount != 0 {
		t.Fatalf("expected legacy live_channels cleared, got count=%d err=%v", chCount, err)
	}
}

func TestMigrateLiveIPTVApiAndEpg_PreservesCurrentSchemaData(t *testing.T) {
	testDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := testDB.AutoMigrate(&model.LiveSource{}, &model.LiveChannel{}); err != nil {
		t.Fatalf("AutoMigrate current schema: %v", err)
	}
	src := model.LiveSource{ManagedKey: model.LiveManagedKeyIPTVApi, Name: "IPTV-API", Kind: model.LiveSourceKindM3U, Enabled: true}
	if err := testDB.Create(&src).Error; err != nil {
		t.Fatalf("create source: %v", err)
	}
	ch := model.LiveChannel{SourceID: src.ID, GroupName: "央视", Name: "CCTV1", NormName: "CCTV1", MergeKey: "CCTV1", StreamURL: "https://example.test/1.m3u8", Enabled: true}
	if err := testDB.Create(&ch).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}

	if err := migrateLiveIPTVApiAndEpg(testDB); err != nil {
		t.Fatalf("migrateLiveIPTVApiAndEpg failed: %v", err)
	}
	var srcCount, chCount int64
	if err := testDB.Model(&model.LiveSource{}).Count(&srcCount).Error; err != nil || srcCount != 1 {
		t.Fatalf("expected current live_sources preserved, got count=%d err=%v", srcCount, err)
	}
	if err := testDB.Model(&model.LiveChannel{}).Count(&chCount).Error; err != nil || chCount != 1 {
		t.Fatalf("expected current live_channels preserved, got count=%d err=%v", chCount, err)
	}
}
