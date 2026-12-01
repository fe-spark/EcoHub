package collect

import (
	"testing"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/testutil"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 验证历史软删除的影片档案（deleted_at IS NOT NULL）也能被分批物理清理干净
func TestDelCollectResource_CleansSoftDeletedFilmsPhysically(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	origMdb := db.Mdb
	db.Mdb = gdb
	t.Cleanup(func() { db.Mdb = origMdb })
	if err := gdb.AutoMigrate(model.AllModels...); err != nil {
		t.Fatal(err)
	}

	src := model.FilmSource{
		Id:    "src_soft_del_test",
		Name:  "SoftDelTest",
		Uri:   "http://soft.test",
		State: true,
	}
	if err := gdb.Create(&src).Error; err != nil {
		t.Fatal(err)
	}

	film := &model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{
			Mid:           9999,
			FirstSourceId: src.Id,
		},
		FilmIndexContent: model.FilmIndexContent{
			Name: "已软删除影片",
		},
	}
	if err := gdb.Create(film).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Delete(film).Error; err != nil {
		t.Fatal(err)
	}

	var softCount int64
	gdb.Unscoped().Model(&model.FilmIndex{}).Where("mid = ?", 9999).Count(&softCount)
	if softCount != 1 {
		t.Fatalf("expected 1 soft deleted film, got %d", softCount)
	}

	if _, err := DelCollectResource(src.Id); err != nil {
		t.Fatalf("DelCollectResource failed: %v", err)
	}

	gdb.Unscoped().Model(&model.FilmIndex{}).Where("mid = ?", 9999).Count(&softCount)
	if softCount != 0 {
		t.Fatalf("soft deleted film must be physically deleted, remaining=%d", softCount)
	}
}

func TestTVBoxConfigLifecycle_CleanDataPreservesAndDeletePrunesRefs(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	origMdb := db.Mdb
	db.Mdb = gdb
	t.Cleanup(func() { db.Mdb = origMdb })
	if err := gdb.AutoMigrate(model.AllModels...); err != nil {
		t.Fatal(err)
	}

	if err := ReplaceCollectSources([]model.FilmSource{
		{Id: "src_a", Name: "A", Uri: "http://a.test", State: true, Sort: 1},
		{Id: "src_b", Name: "B", Uri: "http://b.test", State: true, Sort: 2},
		{Id: "src_c", Name: "C", Uri: "http://c.test", State: true, Sort: 3},
	}); err != nil {
		t.Fatal(err)
	}

	if err := repobase.SaveTVBoxConfig("src_a", model.TVBoxConfig{
		FilterSources:    true,
		AllowedSourceIDs: []string{"src_b", "src_c"},
		DirectSourceIDs:  []string{"src_b", "src_c"},
		CustomDirectSites: []model.TVBoxDirectSite{
			{Name: "自定义直连", Type: 1, API: "http://custom.test", Searchable: true, Enabled: true},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repobase.SaveTVBoxConfig("src_b", model.TVBoxConfig{
		FilterSources: true,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 清空数据（如分类树变更重清 / CleanCollectSourceData）不应删除 TVBox 配置
	if _, err := CleanCollectSourceData("src_a"); err != nil {
		t.Fatalf("CleanCollectSourceData: %v", err)
	}
	cfgA, err := repobase.GetTVBoxConfig("src_a")
	if err != nil {
		t.Fatal(err)
	}
	if !cfgA.FilterSources || len(cfgA.CustomDirectSites) != 1 {
		t.Fatalf("CleanCollectSourceData should preserve TVBoxConfig, got %+v", cfgA)
	}

	// 2. 删除站点 src_b 应删除 src_b 自身配置，并从 src_a 引用列表中剔除 src_b
	if _, err := DelCollectResource("src_b"); err != nil {
		t.Fatalf("DelCollectResource src_b: %v", err)
	}
	all, err := repobase.ListAllTVBoxConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].SourceID != "src_a" {
		t.Fatalf("expected only src_a config remaining, got %+v", all)
	}
	if len(all[0].AllowedSourceIDs) != 1 || all[0].AllowedSourceIDs[0] != "src_c" {
		t.Fatalf("expected src_b pruned from AllowedSourceIDs, got %+v", all[0].AllowedSourceIDs)
	}
	if len(all[0].DirectSourceIDs) != 1 || all[0].DirectSourceIDs[0] != "src_c" {
		t.Fatalf("expected src_b pruned from DirectSourceIDs, got %+v", all[0].DirectSourceIDs)
	}

	// 3. ReplaceCollectSources 移除 src_c 后应同步剔除 src_a 中的 src_c 引用
	if err := ReplaceCollectSources([]model.FilmSource{
		{Id: "src_a", Name: "A", Uri: "http://a.test", State: true, Sort: 1},
	}); err != nil {
		t.Fatalf("ReplaceCollectSources: %v", err)
	}
	cfgAfterReplace, err := repobase.GetTVBoxConfig("src_a")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfgAfterReplace.AllowedSourceIDs) != 0 || len(cfgAfterReplace.DirectSourceIDs) != 0 {
		t.Fatalf("expected src_c pruned after ReplaceCollectSources, got %+v", cfgAfterReplace)
	}
}
