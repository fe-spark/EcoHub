package film

import (
	"context"
	"os"
	"testing"

	"server/internal/film/catalog"
	"server/internal/film/snapshot"
	"server/internal/film/writer"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/sourcecatalog"
	"server/internal/taxonomy"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupCrossImportMySQL(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("ECOHUB_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("ECOHUB_TEST_MYSQL_DSN 未设置，跳过 MySQL 测试")
	}
	gdb, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	_ = gdb.Migrator().DropTable(model.AllModels...)
	if err := gdb.AutoMigrate(model.AllModels...); err != nil {
		t.Fatalf("migrate mysql models: %v", err)
	}
	// 显式创建与生产一致的 idx_film_index_import_origin 复合索引以激活 USE INDEX 与 MySQL 分批清理路径
	if !snapshot.TableIndexReady(gdb, model.TableFilmIndex, model.FilmIndexImportOriginIndex) {
		if err := gdb.Exec(
			"CREATE INDEX `" + model.FilmIndexImportOriginIndex + "` ON `" + model.TableFilmIndex + "` (import_source_id, import_source_mid, first_source_id)",
		).Error; err != nil {
			t.Fatalf("create %s: %v", model.FilmIndexImportOriginIndex, err)
		}
	}

	origMdb, origRdb := db.Mdb, db.Rdb
	db.Mdb, db.Rdb = gdb, nil
	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
		_ = sourcecatalog.RefreshCollectSourceCatalog()
		db.Mdb, db.Rdb = origMdb, origRdb
	})
	return gdb
}

func TestCrossImportMySQL_PrimarySwitchAndOriginDelete(t *testing.T) {
	gdb := setupCrossImportMySQL(t)
	srv := new(FilmService)
	ctx := context.Background()

	sources := []model.FilmSource{
		{Id: "src1", Name: "主站一", Uri: "http://src1.test", State: true, Sort: 0},
		{Id: "src2", Name: "源站二", Uri: "http://src2.test", State: true, Sort: 1},
		{Id: "src4", Name: "新主站四", Uri: "http://src4.test", State: true, Sort: 2},
	}
	if err := gdb.Create(&sources).Error; err != nil {
		t.Fatal(err)
	}
	if err := sourcecatalog.RefreshCollectSourceCatalog(); err != nil {
		t.Fatal(err)
	}
	if err := sourcecatalog.SetPrimarySourceID("src1"); err != nil {
		t.Fatal(err)
	}

	if err := gdb.Create([]model.Category{
		{Id: 100, Pid: 0, Name: "电影", StableKey: "movie", Show: true, Sort: 1},
		{Id: 101, Pid: 100, Name: "动作片", StableKey: "action", Show: true, Sort: 1},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create([]model.SourceCategory{
		{SourceId: "src1", SourceTypeId: 1, RawName: "电影", Sort: 1},
		{SourceId: "src1", SourceTypeId: 11, ParentSourceTypeId: 1, RawName: "动作片", Sort: 1},
		{SourceId: "src2", SourceTypeId: 21, RawName: "动作片", Sort: 1},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create([]model.CategoryMapping{
		{SourceId: "src1", SourceTypeId: 1, CategoryId: 100},
		{SourceId: "src1", SourceTypeId: 11, CategoryId: 101},
		{SourceId: "src2", SourceTypeId: 21, CategoryId: 101},
	}).Error; err != nil {
		t.Fatal(err)
	}
	taxonomy.RefreshCategoryCache()
	taxonomy.InitMappingEngine()

	// 源站 src2 的原片 mid=888（含对应 source_mid 映射与初始 1 集）
	if err := gdb.Create(&model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{Mid: 888, FirstSourceId: "src2"},
		FilmIndexCategory: model.FilmIndexCategory{Pid: 100, Cid: 101, CName: "动作片", CategoryKey: "source:src2:21"},
		FilmIndexContent:  model.FilmIndexContent{Name: "MySQL追更测试片", Remarks: "第1集"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.MovieSourceMapping{GlobalMid: 888, SourceId: "src2", SourceMid: 50888}).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.FilmSourcePlaylist{
		Mid: 888, SourceId: "src2", LineKind: model.LineKindPlay, GroupIndex: 0,
		GroupName: "量子线", EpisodeCount: 1, LastEpisode: "第1集",
		Content: `[{"episode":"第1集","link":"https://cdn.test/888-1.m3u8"}]`,
	}).Error; err != nil {
		t.Fatal(err)
	}

	res, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src1",
		SourceId:             "src2",
		SourceMid:            888,
		SelectedGroupIndices: []int{0},
		SyncLineNames:        []string{"量子线"},
		Cid:                  11,
	})
	if err != nil || !res.Imported || res.Mid <= 0 {
		t.Fatalf("ImportFilm failed: res=%+v err=%v", res, err)
	}

	// 1. 切换主站到第三方站点 src4，验证 src2 采集更新后仍在 src1 追更
	if err := sourcecatalog.SetPrimarySourceID("src4"); err != nil {
		t.Fatalf("SetPrimarySourceID src4: %v", err)
	}
	src2 := sourcecatalog.FindCollectSourceById("src2")
	mids1, err := writer.SaveCollectedPeerDetails(ctx, src2, 1, []model.MovieDetail{
		{
			Id:       50888,
			Cid:      21,
			Name:     "MySQL追更测试片",
			PlayFrom: []string{"量子线"},
			PlayList: [][]model.MovieUrlInfo{{
				{Episode: "第1集", Link: "https://cdn.test/888-1.m3u8"},
				{Episode: "第2集", Link: "https://cdn.test/888-2.m3u8"},
			}},
			MovieDescriptor: model.MovieDescriptor{UpdateTime: "2026-12-08 10:00:00"},
		},
	})
	if err != nil {
		t.Fatalf("peer collect after switching to src4: %v", err)
	}
	if len(mids1.SyncedPrimary) != 1 || mids1.SyncedPrimary[0] != res.Mid {
		t.Fatalf("expected mid=%d synced after switch to src4, got %v", res.Mid, mids1.SyncedPrimary)
	}

	// 2. 将源站 src2 自己切为主站，验证 src2 采集更新依然追更 src1 导入片
	if err := sourcecatalog.SetPrimarySourceID("src2"); err != nil {
		t.Fatalf("SetPrimarySourceID src2: %v", err)
	}
	mids2, err := writer.SaveCollectedPeerDetails(ctx, src2, 1, []model.MovieDetail{
		{
			Id:       50888,
			Cid:      21,
			Name:     "MySQL追更测试片",
			PlayFrom: []string{"量子线"},
			PlayList: [][]model.MovieUrlInfo{{
				{Episode: "第1集", Link: "https://cdn.test/888-1.m3u8"},
				{Episode: "第2集", Link: "https://cdn.test/888-2.m3u8"},
				{Episode: "第3集", Link: "https://cdn.test/888-3.m3u8"},
			}},
			MovieDescriptor: model.MovieDescriptor{UpdateTime: "2026-12-08 11:00:00"},
		},
	})
	if err != nil {
		t.Fatalf("peer collect after switching to src2: %v", err)
	}
	if len(mids2.SyncedPrimary) != 1 || mids2.SyncedPrimary[0] != res.Mid {
		t.Fatalf("expected mid=%d synced after switching to origin src2, got %v", res.Mid, mids2.SyncedPrimary)
	}

	var idxRow model.FilmIndex
	if err := gdb.Where("mid = ?", res.Mid).First(&idxRow).Error; err != nil {
		t.Fatal(err)
	}
	if idxRow.Remarks != "第3集" || idxRow.UpdateReason != "来源追更" {
		t.Fatalf("expected 第3集 / 来源追更 on src1, got %+v", idxRow)
	}

	// 3. 在 src4 再导入一条（构造多条追随记录）然后删站 src2，走 MySQL UPDATE ... LIMIT ? 分批清零
	if err := gdb.Create(&model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{
			Mid:             res.Mid + 10,
			FirstSourceId:   "src4",
			ImportSourceId:  "src2",
			ImportSourceMid: 888,
			ImportAutoSync:  true,
			ImportSyncLines: `["量子线"]`,
		},
		FilmIndexCategory: model.FilmIndexCategory{Pid: 100, Cid: 101, CName: "动作片"},
		FilmIndexContent:  model.FilmIndexContent{Name: "第二条追随片"},
	}).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := catalog.CleanSourceDataBatched("src2"); err != nil {
		t.Fatalf("CleanSourceDataBatched src2: %v", err)
	}
	if err := gdb.Transaction(func(tx *gorm.DB) error {
		return catalog.AssertSourceDataCleanedTx(tx, "src2")
	}); err != nil {
		t.Fatalf("AssertSourceDataCleanedTx src2: %v", err)
	}

	// 验证两部导入档案保留，且追随字段全部清零
	var kept []model.FilmIndex
	if err := gdb.Where("mid IN ?", []int64{res.Mid, res.Mid + 10}).Order("mid ASC").Find(&kept).Error; err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 {
		t.Fatalf("expected both imported films preserved, got %d", len(kept))
	}
	for _, item := range kept {
		if item.ImportSourceId != "" || item.ImportSourceMid != 0 || item.ImportAutoSync || item.ImportSyncLines != "" {
			t.Fatalf("expected mysql tracking cleared for mid=%d, got %+v", item.Mid, item)
		}
	}
	var pl model.FilmSourcePlaylist
	if err := gdb.Where("mid = ? AND source_id = ? AND line_kind = ?", res.Mid, "src1", model.LineKindPlay).First(&pl).Error; err != nil {
		t.Fatalf("expected src1 playlist preserved after src2 delete: %v", err)
	}
	if pl.EpisodeCount != 3 || pl.LastEpisode != "第3集" {
		t.Fatalf("expected 3 episodes preserved on src1, got %+v", pl)
	}
}

func TestCrossImportMySQL_FallbackCleanWithoutOriginIndex(t *testing.T) {
	gdb := setupCrossImportMySQL(t)

	// 故意删除 idx_film_index_import_origin 模拟升级建索引未完成窗口
	if err := gdb.Exec("DROP INDEX `" + model.FilmIndexImportOriginIndex + "` ON `" + model.TableFilmIndex + "`").Error; err != nil {
		t.Fatalf("drop origin index: %v", err)
	}
	if err := gdb.Create([]model.FilmIndex{
		{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: 701, FirstSourceId: "src_dead"},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 100, Cid: 101, CName: "动作片"},
			FilmIndexContent:  model.FilmIndexContent{Name: "被删站原片"},
		},
		{
			FilmIndexIdentity: model.FilmIndexIdentity{
				Mid:             702,
				FirstSourceId:   "src1",
				ImportSourceId:  "src_dead",
				ImportSourceMid: 701,
				ImportAutoSync:  true,
				ImportSyncLines: `["默认线"]`,
			},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 100, Cid: 101, CName: "动作片"},
			FilmIndexContent:  model.FilmIndexContent{Name: "无索引导入保留片"},
		},
	}).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := catalog.CleanSourceDataBatched("src_dead"); err != nil {
		t.Fatalf("CleanSourceDataBatched without origin index: %v", err)
	}
	if err := gdb.Transaction(func(tx *gorm.DB) error {
		return catalog.AssertSourceDataCleanedTx(tx, "src_dead")
	}); err != nil {
		t.Fatalf("AssertSourceDataCleanedTx without origin index: %v", err)
	}

	var kept model.FilmIndex
	if err := gdb.Where("mid = ?", 702).First(&kept).Error; err != nil {
		t.Fatalf("expected mid=702 preserved: %v", err)
	}
	if kept.ImportSourceId != "" || kept.ImportSourceMid != 0 || kept.ImportAutoSync || kept.ImportSyncLines != "" {
		t.Fatalf("expected cursor fallback cleared tracking on mid=702, got %+v", kept)
	}
}
