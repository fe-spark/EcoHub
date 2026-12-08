package film

import (
	"context"
	"errors"
	"strings"
	"testing"

	"server/internal/film/catalog"
	"server/internal/film/shared"
	"server/internal/film/snapshot"
	"server/internal/film/writer"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/sourcecatalog"
	"server/internal/taxonomy"

	"gorm.io/gorm"
)

func seedCrossImportEnv(t *testing.T) {
	t.Helper()
	gdb := setupFilmServiceTestDB(t)
	if err := gdb.AutoMigrate(model.AllModels...); err != nil {
		t.Fatalf("migrate models: %v", err)
	}
	origRdb := db.Rdb
	db.Rdb = nil
	t.Cleanup(func() { db.Rdb = origRdb })

	// Seed primary src1 (enabled, sort=0) & secondary src2 (enabled, sort=1) & disabled src3
	sources := []model.FilmSource{
		{Id: "src1", Name: "主站一", Uri: "http://src1.test", State: true, Sort: 0},
		{Id: "src2", Name: "副站二", Uri: "http://src2.test", State: true, Sort: 1, DomainReplaceRules: "old.cdn.test => new.cdn.test"},
		{Id: "src3", Name: "停用站", Uri: "http://src3.test", State: false, Sort: 2},
	}
	for _, s := range sources {
		if err := gdb.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := sourcecatalog.RefreshCollectSourceCatalog(); err != nil {
		t.Fatal(err)
	}

	// Seed categories for src1 (visible type 11 -> 动作片, hidden type 12 -> 福利片) and src2 (type 21 -> 动作片)
	cats := []model.Category{
		{Id: 100, Pid: 0, Name: "电影", StableKey: "movie", Show: true, Sort: 1},
		{Id: 101, Pid: 100, Name: "动作片", StableKey: "action", Show: true, Sort: 1},
		{Id: 102, Pid: 100, Name: "福利片", StableKey: "adult", Show: false, Sort: 2},
	}
	for _, c := range cats {
		if err := gdb.Create(&c).Error; err != nil {
			t.Fatal(err)
		}
	}
	gdb.Model(&model.Category{}).Where("id = ?", 102).Update("show", false)

	srcCats := []model.SourceCategory{
		{SourceId: "src1", SourceTypeId: 1, RawName: "电影", Sort: 1},
		{SourceId: "src1", SourceTypeId: 11, ParentSourceTypeId: 1, RawName: "动作片", Sort: 1},
		{SourceId: "src1", SourceTypeId: 12, ParentSourceTypeId: 1, RawName: "福利片", Sort: 2},
		{SourceId: "src2", SourceTypeId: 21, RawName: "动作片", Sort: 1},
	}
	for _, sc := range srcCats {
		if err := gdb.Create(&sc).Error; err != nil {
			t.Fatal(err)
		}
	}

	mappings := []model.CategoryMapping{
		{SourceId: "src1", SourceTypeId: 1, CategoryId: 100},
		{SourceId: "src1", SourceTypeId: 11, CategoryId: 101},
		{SourceId: "src1", SourceTypeId: 12, CategoryId: 102},
		{SourceId: "src2", SourceTypeId: 21, CategoryId: 101},
	}
	for _, m := range mappings {
		if err := gdb.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
	}
	taxonomy.RefreshCategoryCache()
	taxonomy.InitMappingEngine()

	// Seed source film mid=888 on src2 with a src2 line AND an unrelated src3 line (to verify line isolation)
	if err := gdb.Create(&model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{Mid: 888, FirstSourceId: "src2", DbId: 55501},
		FilmIndexCategory: model.FilmIndexCategory{
			Pid: 100, Cid: 101, CName: "动作片",
			CategoryKey: "source:src2:21", RootCategoryKey: "source:src2:21",
		},
		FilmIndexContent: model.FilmIndexContent{
			Name: "跨站动作大片", Year: 2025, Remarks: "HD中字", Actor: "主演甲",
			Picture: "http://img.test/888.jpg", Hits: 77,
		},
	}).Error; err != nil {
		t.Fatal(err)
	}
	gdb.Create(&model.FilmSourcePlaylist{
		Mid: 888, SourceId: "src2", LineKind: model.LineKindPlay, GroupIndex: 0,
		GroupName: "量子线", EpisodeCount: 1, LastEpisode: "HD",
		Content: `[{"episode":"HD","link":"https://old.cdn.test/888.m3u8"}]`,
	})
	gdb.Create(&model.FilmSourcePlaylist{
		Mid: 888, SourceId: "src3", LineKind: model.LineKindPlay, GroupIndex: 0,
		GroupName: "禁用站线", EpisodeCount: 1, LastEpisode: "HD",
		Content: `[{"episode":"HD","link":"https://src3.test/888.m3u8"}]`,
	})
}

func TestPreviewAndImportFilm_FullWorkflow(t *testing.T) {
	seedCrossImportEnv(t)
	srv := new(FilmService)
	ctx := context.Background()

	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
	})

	// 1. Preview isolates src2 line only & applies src2 DomainReplaceRules & suggests primary cid=11 (动作片)
	preview, err := srv.PreviewFilmImport(ctx, "src2", 888, "src1")
	if err != nil {
		t.Fatalf("preview failed: %v", err)
	}
	if len(preview.Lines) != 1 || preview.Lines[0].GroupName != "量子线" {
		t.Fatalf("expected single src2 line only, got %+v", preview.Lines)
	}
	if preview.Lines[0].Links[0].Link != "https://new.cdn.test/888.m3u8" {
		t.Fatalf("expected domain replace rule applied, got %s", preview.Lines[0].Links[0].Link)
	}
	if preview.SuggestedCid == nil || *preview.SuggestedCid != 11 {
		t.Fatalf("expected suggestedCid=11, got %v", preview.SuggestedCid)
	}
	if len(preview.Duplicates) != 0 {
		t.Fatalf("expected zero primary duplicates initially, got %+v", preview.Duplicates)
	}

	// 2. Guardrails: ErrPrimaryMismatch, hidden category cid=12, synthetic cid, disabled source src3, pre-write homeTarget failure
	if _, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src2",
		SourceId:             "src2",
		SourceMid:            888,
		SelectedGroupIndices: []int{0},
		Cid:                  11,
	}); !errors.Is(err, sourcecatalog.ErrPrimaryMismatch) {
		t.Fatalf("expected ErrPrimaryMismatch, got %v", err)
	}

	if _, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src1",
		SourceId:             "src2",
		SourceMid:            888,
		SelectedGroupIndices: []int{0},
		Cid:                  12, // hidden category
	}); err == nil || !strings.Contains(err.Error(), "隐藏") {
		t.Fatalf("expected hidden category rejection, got %v", err)
	}

	if _, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src1",
		SourceId:             "src2",
		SourceMid:            888,
		SelectedGroupIndices: []int{0},
		Cid:                  catalog.SyntheticRootTypeOffset + 1,
	}); err == nil {
		t.Fatalf("expected synthetic root category rejection")
	}

	if _, err := srv.PreviewFilmImport(ctx, "src3", 888, "src1"); err == nil {
		t.Fatalf("expected disabled source rejected")
	}

	var countBefore int64
	db.Mdb.Model(&model.FilmIndex{}).Count(&countBefore)
	if countBefore != 1 {
		t.Fatalf("expected 0 writes on precheck rejection, got %d films", countBefore)
	}

	// 3. Successful import with customLines & overrides -> origin fields + "跨站导入" + negative mapping + src2 untouched
	customName := "跨站动作大片（精选版）"
	res, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId: "src1",
		SourceId:          "src2",
		SourceMid:         888,
		CustomLines: []FilmImportCustomLine{
			{Name: "精编线", Links: []model.MovieUrlInfo{{Episode: "正片", Link: "https://new.cdn.test/888-cut.m3u8"}}},
		},
		Cid: 11,
		Overrides: &FilmImportOverrides{
			Name: &customName,
		},
	})
	if err != nil {
		t.Fatalf("import failed: %v", err)
	}
	if !res.Imported || res.Reused || res.Mid <= 0 || res.Mid == 888 {
		t.Fatalf("unexpected import result: %+v", res)
	}

	importedFilm, err := FindFilmIndex(res.Mid)
	if err != nil {
		t.Fatalf("load imported film: %v", err)
	}
	if importedFilm.FirstSourceId != "src1" ||
		importedFilm.ImportSourceId != "src2" ||
		importedFilm.ImportSourceMid != 888 ||
		importedFilm.UpdateReason != "跨站导入" ||
		importedFilm.Name != customName {
		t.Fatalf("unexpected imported film metadata: %+v", importedFilm)
	}
	if !writer.IsManualSourceFilm(db.Mdb, res.Mid, "src1", importedFilm.FirstSourceId) {
		t.Fatalf("expected imported film mid=%d to satisfy IsManualSourceFilm", res.Mid)
	}
	var ftsRow model.FilmNameFTS
	if err := db.Mdb.Where("mid = ?", res.Mid).First(&ftsRow).Error; err != nil || ftsRow.Name != customName {
		t.Fatalf("expected film_name_fts synced on import: err=%v row=%+v", err, ftsRow)
	}

	// Verify original src2 film 888 was completely untouched
	origFilm, err := FindFilmIndex(888)
	if err != nil || origFilm.Name != "跨站动作大片" || origFilm.FirstSourceId != "src2" {
		t.Fatalf("original src2 record was mutated: %+v", origFilm)
	}

	// 4. Duplicate retry reuses imported Mid (idempotency)
	resRetry, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src1",
		SourceId:             "src2",
		SourceMid:            888,
		SelectedGroupIndices: []int{0},
		Cid:                  11,
	})
	if err != nil || !resRetry.Reused || resRetry.Mid != res.Mid {
		t.Fatalf("expected retry to reuse mid=%d, got %+v err=%v", res.Mid, resRetry, err)
	}

	// 5. Preview now detects exact duplicate on primary!
	preview2, err := srv.PreviewFilmImport(ctx, "src2", 888, "src1")
	if err != nil || len(preview2.Duplicates) == 0 || preview2.Duplicates[0].Mid != res.Mid || preview2.Duplicates[0].MatchLevel != "exact" || !preview2.Duplicates[0].Visible {
		t.Fatalf("expected exact visible duplicate mid=%d in preview, got %+v err=%v", res.Mid, preview2.Duplicates, err)
	}

	// 6. Updating imported film name syncs film_name_fts
	renamed := "跨站动作大片（终极版）"
	if _, err := srv.SaveFilmDetailWithResult(model.FilmDetailVo{
		Id:       res.Mid,
		SourceId: "src1",
		Cid:      11,
		Pid:      1,
		Name:     renamed,
		PlayFrom: []string{"精编线"},
		PlayLink: "正片$https://new.cdn.test/888-cut.m3u8",
	}); err != nil {
		t.Fatalf("rename imported film failed: %v", err)
	}
	var renamedFTS model.FilmNameFTS
	if err := db.Mdb.Where("mid = ?", res.Mid).First(&renamedFTS).Error; err != nil || renamedFTS.Name != renamed {
		t.Fatalf("expected film_name_fts updated on rename: err=%v row=%+v", err, renamedFTS)
	}

	// 7. Importing a source film that only has customPicture preserves DisplayPicture() without overrides
	if err := db.Mdb.Create(&model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{Mid: 990, FirstSourceId: "src2"},
		FilmIndexCategory: model.FilmIndexCategory{Pid: 100, Cid: 101, CName: "动作片", CategoryKey: "source:src2:21"},
		FilmIndexContent:  model.FilmIndexContent{Name: "自定义海报测试片", IsCustomPicture: true, CustomPicture: "https://img.test/custom-990.jpg"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	db.Mdb.Create(&model.FilmSourcePlaylist{
		Mid: 990, SourceId: "src2", LineKind: model.LineKindPlay, GroupIndex: 0,
		GroupName: "量子线", EpisodeCount: 1, LastEpisode: "HD",
		Content: `[{"episode":"HD","link":"https://old.cdn.test/990.m3u8"}]`,
	})
	resPic, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src1",
		SourceId:             "src2",
		SourceMid:            990,
		SelectedGroupIndices: []int{0},
		Cid:                  11,
	})
	if err != nil {
		t.Fatalf("import custom picture film failed: %v", err)
	}
	picFilm, err := FindFilmIndex(resPic.Mid)
	if err != nil || picFilm.Picture != "https://img.test/custom-990.jpg" {
		t.Fatalf("expected source DisplayPicture preserved on import, got err=%v pic=%q", err, picFilm.Picture)
	}
}

func TestImportFilm_AutoFollowSyncManualProtectionAndManualSync(t *testing.T) {
	seedCrossImportEnv(t)
	srv := new(FilmService)
	ctx := context.Background()

	t.Cleanup(func() {
		OnRefreshOriginSourceFilm = nil
		snapshot.ClearActiveFilmReadModel()
	})

	// Seed src2 film mid=888 mapping and second play line
	if err := db.Mdb.Create(&model.MovieSourceMapping{
		GlobalMid: 888, SourceId: "src2", SourceMid: 50888,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Mdb.Create(&model.FilmSourcePlaylist{
		Mid: 888, SourceId: "src2", LineKind: model.LineKindPlay, GroupIndex: 1,
		GroupName: "备用线", EpisodeCount: 1, LastEpisode: "HD",
		Content: `[{"episode":"HD","link":"https://old.cdn.test/888-b.m3u8"}]`,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. Import selecting only line 0 ("量子线") with custom title & poster
	customName := "主站精选名"
	customPic := "https://img.test/primary-custom.jpg"
	res, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src1",
		SourceId:             "src2",
		SourceMid:            888,
		SelectedGroupIndices: []int{0},
		Cid:                  11,
		Overrides: &FilmImportOverrides{
			Name:    &customName,
			Picture: &customPic,
		},
	})
	if err != nil || !res.Imported || res.Mid <= 0 {
		t.Fatalf("import failed: res=%+v err=%v", res, err)
	}

	// Verify GetStoredFilmDetail exposes import sync metadata
	detailVo, isManual, err := srv.GetStoredFilmDetail(int(res.Mid))
	if err != nil || !isManual || detailVo.ImportSourceId != "src2" || detailVo.ImportSourceMid != 888 ||
		!detailVo.ImportAutoSync || !detailVo.ImportSourceAvailable || len(detailVo.ImportSyncLines) != 1 || detailVo.ImportSyncLines[0] != "量子线" {
		t.Fatalf("unexpected GetStoredFilmDetail import metadata: isManual=%v vo=%+v err=%v", isManual, detailVo, err)
	}

	// 2. Origin src2 collects new episode on both lines + changes name/pic -> only "量子线" syncs to res.Mid; title/pic preserved!
	src2 := sourcecatalog.FindCollectSourceById("src2")
	midsOut, err := writer.SaveCollectedPeerDetails(ctx, src2, 1, []model.MovieDetail{
		{
			Id:       50888,
			Cid:      21,
			Name:     "原站改名大片",
			Picture:  "https://img.test/origin-new.jpg",
			PlayFrom: []string{"量子线", "备用线"},
			PlayList: [][]model.MovieUrlInfo{
				{
					{Episode: "第1集", Link: "https://old.cdn.test/888-1.m3u8"},
					{Episode: "第2集", Link: "https://old.cdn.test/888-2.m3u8"},
				},
				{
					{Episode: "第1集", Link: "https://old.cdn.test/888-b1.m3u8"},
					{Episode: "第2集", Link: "https://old.cdn.test/888-b2.m3u8"},
				},
			},
			MovieDescriptor: model.MovieDescriptor{
				UpdateTime: "2026-12-07 14:00:00",
			},
		},
	})
	if err != nil {
		t.Fatalf("peer collect failed: %v", err)
	}
	foundSynced := false
	for _, m := range midsOut.SyncedPrimary {
		if m == res.Mid {
			foundSynced = true
			break
		}
	}
	if !foundSynced {
		t.Fatalf("expected imported mid=%d included in peer collect syncedPrimary mids=%v", res.Mid, midsOut.SyncedPrimary)
	}

	syncedFilm, err := FindFilmIndex(res.Mid)
	if err != nil {
		t.Fatal(err)
	}
	if syncedFilm.Name != customName || syncedFilm.Picture != customPic || syncedFilm.UpdateReason != "来源追更" || syncedFilm.Remarks != "第2集" {
		t.Fatalf("unexpected auto-synced film state: %+v", syncedFilm)
	}
	var primaryLines []model.FilmSourcePlaylist
	if err := db.Mdb.Where("mid = ? AND source_id = ? AND line_kind = ?", res.Mid, "src1", model.LineKindPlay).Find(&primaryLines).Error; err != nil {
		t.Fatal(err)
	}
	if len(primaryLines) != 1 || primaryLines[0].GroupName != "量子线" || primaryLines[0].EpisodeCount != 2 ||
		!strings.Contains(primaryLines[0].Content, "https://new.cdn.test/888-2.m3u8") {
		t.Fatalf("expected only 量子线 synced with domain replace applied, got %+v", primaryLines)
	}

	// 3. Manual line modification automatically turns off import_auto_sync
	if _, err := srv.SaveFilmDetailWithResult(model.FilmDetailVo{
		Id:                res.Mid,
		SourceId:          "src1",
		Cid:               11,
		Pid:               1,
		Name:              customName,
		PlayFrom:          []string{"手工自建线"},
		PlayLink:          "手工集$https://manual.test/1.m3u8",
		ManualLinesUpdate: true,
	}); err != nil {
		t.Fatalf("manual line edit failed: %v", err)
	}
	afterManual, err := FindFilmIndex(res.Mid)
	if err != nil || afterManual.ImportAutoSync {
		t.Fatalf("expected import_auto_sync auto-disabled after manual line change, got %+v err=%v", afterManual, err)
	}

	// Subsequent origin collect should NOT overwrite manually edited lines
	if _, err := writer.SaveCollectedPeerDetails(ctx, src2, 1, []model.MovieDetail{
		{
			Id:       50888,
			Cid:      21,
			Name:     "原站改名大片",
			PlayFrom: []string{"量子线"},
			PlayList: [][]model.MovieUrlInfo{{
				{Episode: "第1集", Link: "https://old.cdn.test/888-1.m3u8"},
				{Episode: "第2集", Link: "https://old.cdn.test/888-2.m3u8"},
				{Episode: "第3集", Link: "https://old.cdn.test/888-3.m3u8"},
			}},
			MovieDescriptor: model.MovieDescriptor{UpdateTime: "2026-12-07 14:05:00"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	var manualLinesAfter []model.FilmSourcePlaylist
	db.Mdb.Where("mid = ? AND source_id = ? AND line_kind = ?", res.Mid, "src1", model.LineKindPlay).Find(&manualLinesAfter)
	if len(manualLinesAfter) != 1 || manualLinesAfter[0].GroupName != "手工自建线" {
		t.Fatalf("manual lines should not be overwritten when import_auto_sync=false, got %+v", manualLinesAfter)
	}

	// 4. Manual SyncImportedFilm pulls upstream via hook & updates lines even when import_auto_sync=false
	var hookCalled bool
	OnRefreshOriginSourceFilm = func(_ context.Context, sourceID string, upstreamSourceMid int64) error {
		hookCalled = sourceID == "src2" && upstreamSourceMid == 50888
		return nil
	}
	syncRes, err := srv.SyncImportedFilm(ctx, FilmImportSyncReq{
		ExpectedPrimaryId: "src1",
		Mid:               res.Mid,
	})
	if err != nil || !hookCalled || !syncRes.Synced || !syncRes.LinesUpdated || syncRes.Remarks != "第3集" {
		t.Fatalf("manual sync mismatch: hook=%v res=%+v err=%v", hookCalled, syncRes, err)
	}
	manualSyncedFilm, _ := FindFilmIndex(res.Mid)
	if manualSyncedFilm.UpdateReason != "手动同步来源" {
		t.Fatalf("expected UpdateReason=手动同步来源, got %q", manualSyncedFilm.UpdateReason)
	}

	// 5. Disabled origin source is reported unavailable and rejected by SyncImportedFilm
	db.Mdb.Model(&model.FilmSource{}).Where("id = ?", "src2").Update("state", false)
	_ = sourcecatalog.RefreshCollectSourceCatalog()
	disabledVo, _, _ := srv.GetStoredFilmDetail(int(res.Mid))
	if disabledVo.ImportSourceAvailable {
		t.Fatalf("expected ImportSourceAvailable=false when origin source disabled")
	}
	if _, err := srv.SyncImportedFilm(ctx, FilmImportSyncReq{ExpectedPrimaryId: "src1", Mid: res.Mid}); err == nil {
		t.Fatalf("expected SyncImportedFilm to reject disabled origin source")
	}
}

func TestSyncImportedFilm_AutoSyncEnabledWithOriginRefresh(t *testing.T) {
	seedCrossImportEnv(t)
	srv := new(FilmService)
	ctx := context.Background()

	t.Cleanup(func() {
		OnRefreshOriginSourceFilm = nil
		snapshot.ClearActiveFilmReadModel()
	})

	if err := db.Mdb.Create(&model.MovieSourceMapping{
		GlobalMid: 888, SourceId: "src2", SourceMid: 50888,
	}).Error; err != nil {
		t.Fatal(err)
	}

	res, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src1",
		SourceId:             "src2",
		SourceMid:            888,
		SelectedGroupIndices: []int{0},
		Cid:                  11,
	})
	if err != nil || !res.Imported || res.Mid <= 0 {
		t.Fatalf("import failed: res=%+v err=%v", res, err)
	}

	// Simulate OnRefreshOriginSourceFilm collecting upstream Ep 4 into src2 while import_auto_sync=true
	src2 := sourcecatalog.FindCollectSourceById("src2")
	OnRefreshOriginSourceFilm = func(hookCtx context.Context, sourceID string, upstreamSourceMid int64) error {
		if sourceID != "src2" || upstreamSourceMid != 50888 {
			t.Fatalf("unexpected hook args: sourceID=%s upstream=%d", sourceID, upstreamSourceMid)
		}
		_, saveErr := writer.SaveCollectedPeerDetails(hookCtx, src2, 1, []model.MovieDetail{
			{
				Id:       50888,
				Cid:      21,
				Name:     "跨站来源原片",
				PlayFrom: []string{"量子线"},
				PlayList: [][]model.MovieUrlInfo{{
					{Episode: "第1集", Link: "https://old.cdn.test/888-1.m3u8"},
					{Episode: "第4集", Link: "https://old.cdn.test/888-4.m3u8"},
				}},
				MovieDescriptor: model.MovieDescriptor{UpdateTime: "2026-12-07 14:20:00"},
			},
		})
		return saveErr
	}

	syncRes, err := srv.SyncImportedFilm(ctx, FilmImportSyncReq{
		ExpectedPrimaryId: "src1",
		Mid:               res.Mid,
	})
	if err != nil {
		t.Fatalf("SyncImportedFilm failed: %v", err)
	}
	if !syncRes.Synced || !syncRes.LinesUpdated || syncRes.Remarks != "第4集" {
		t.Fatalf("expected LinesUpdated=true & Remarks=第4集 when autoSync=true refreshed origin, got %+v", syncRes)
	}
	updated, err := FindFilmIndex(res.Mid)
	if err != nil || updated.UpdateReason != "手动同步来源" {
		t.Fatalf("expected UpdateReason=手动同步来源, got %+v err=%v", updated, err)
	}
}

func TestSyncImportedFilm_MissingOriginMappingReturnsError(t *testing.T) {
	seedCrossImportEnv(t)
	srv := new(FilmService)
	ctx := context.Background()

	t.Cleanup(func() {
		OnRefreshOriginSourceFilm = nil
		snapshot.ClearActiveFilmReadModel()
	})

	res, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src1",
		SourceId:             "src2",
		SourceMid:            888,
		SelectedGroupIndices: []int{0},
		Cid:                  11,
	})
	if err != nil || res.Mid <= 0 {
		t.Fatalf("import failed: res=%+v err=%v", res, err)
	}

	hookCalled := false
	OnRefreshOriginSourceFilm = func(_ context.Context, _ string, _ int64) error {
		hookCalled = true
		return nil
	}
	if _, err := srv.SyncImportedFilm(ctx, FilmImportSyncReq{
		ExpectedPrimaryId: "src1",
		Mid:               res.Mid,
	}); err == nil {
		t.Fatalf("expected error when origin movie_source_mapping is missing")
	}
	if hookCalled {
		t.Fatalf("OnRefreshOriginSourceFilm should not be called without mapping")
	}
}

func TestImportFilm_FieldIntegrityAndSyncLineUpdates(t *testing.T) {
	seedCrossImportEnv(t)
	srv := new(FilmService)
	ctx := context.Background()

	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
	})

	// Add second origin line so GetStoredFilmDetail exposes full ImportOriginLines
	if err := db.Mdb.Create(&model.FilmSourcePlaylist{
		Mid: 888, SourceId: "src2", LineKind: model.LineKindPlay, GroupIndex: 1,
		GroupName: "备用线", EpisodeCount: 1, LastEpisode: "HD",
		Content: `[{"episode":"HD","link":"https://old.cdn.test/888-b.m3u8"}]`,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 1. Self-import (src1 -> src1) must be rejected in both Preview and Import
	if _, err := srv.PreviewFilmImport(ctx, "src1", 888, "src1"); err == nil {
		t.Fatalf("expected same-source preview rejected")
	}
	if _, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId:    "src1",
		SourceId:             "src1",
		SourceMid:            888,
		SelectedGroupIndices: []int{0},
		Cid:                  11,
	}); err == nil {
		t.Fatalf("expected self-import rejected")
	}

	// 2. Oversized SyncLineNames (>512 runes) must be rejected cleanly
	tooLongLine := strings.Repeat("超长线路名", 110)
	if _, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId: "src1",
		SourceId:          "src2",
		SourceMid:         888,
		CustomLines:       []FilmImportCustomLine{{Name: "量子线", Links: []model.MovieUrlInfo{{Episode: "正片", Link: "https://new.cdn.test/1.m3u8"}}}},
		SyncLineNames:     []string{tooLongLine},
		Cid:               11,
	}); err == nil {
		t.Fatalf("expected oversized syncLineNames rejected")
	}

	// 3. Explicit Remarks, Year (overriding ReleaseDate year), and custom poster locks are preserved
	customRemarks := "全13集完结"
	customYear := "2024"
	releaseDate := "2026-12-07"
	isCustom := true
	customPic := "https://img.test/custom-poster.jpg"
	customSlide := "https://img.test/custom-slide.jpg"
	res, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId: "src1",
		SourceId:          "src2",
		SourceMid:         888,
		CustomLines: []FilmImportCustomLine{
			{Name: "量子线", Links: []model.MovieUrlInfo{{Episode: "第13集", Link: "https://new.cdn.test/13.m3u8"}}},
		},
		SyncLineNames: []string{"量子线"},
		Cid:           11,
		Overrides: &FilmImportOverrides{
			Remarks:            &customRemarks,
			Year:               &customYear,
			ReleaseDate:        &releaseDate,
			IsCustomPicture:    &isCustom,
			CustomPicture:      &customPic,
			CustomPictureSlide: &customSlide,
		},
	})
	if err != nil {
		t.Fatalf("import failed: %v", err)
	}

	imported, err := FindFilmIndex(res.Mid)
	if err != nil {
		t.Fatalf("load imported film: %v", err)
	}
	if imported.Remarks != customRemarks {
		t.Fatalf("expected Remarks=%q preserved on import, got %q", customRemarks, imported.Remarks)
	}
	if imported.Year != 2024 {
		t.Fatalf("expected explicit Year=2024 preserved despite ReleaseDate=%s, got %d", releaseDate, imported.Year)
	}
	locks := model.LockedColumns(imported.LockedFields)
	if _, ok := locks["picture"]; !ok {
		t.Fatalf("expected poster lock recorded in LockedFields, got %q", imported.LockedFields)
	}
	if _, ok := locks["picture_slide"]; !ok {
		t.Fatalf("expected backdrop lock recorded in LockedFields, got %q", imported.LockedFields)
	}

	// 4. Re-enabling ImportAutoSync (false -> true) on save immediately re-syncs origin playlists instead of keeping stale manual edits
	autoOff := false
	if _, err := srv.SaveFilmDetailWithResult(model.FilmDetailVo{
		Id:                res.Mid,
		SourceId:          "src1",
		Cid:               11,
		Pid:               1,
		Name:              imported.Name,
		ImportAutoSync:    &autoOff,
		PlayFrom:          []string{"手工修改线"},
		PlayLink:          "手改$https://manual.test/edited.m3u8",
		ManualLinesUpdate: true,
	}); err != nil {
		t.Fatalf("manual edit save failed: %v", err)
	}
	autoOn := true
	if _, err := srv.SaveFilmDetailWithResult(model.FilmDetailVo{
		Id:             res.Mid,
		SourceId:       "src1",
		Cid:            11,
		Pid:            1,
		Name:           imported.Name,
		ImportAutoSync: &autoOn,
	}); err != nil {
		t.Fatalf("re-enable autoSync save failed: %v", err)
	}
	var syncedBack []model.FilmSourcePlaylist
	if err := db.Mdb.Where("mid = ? AND source_id = ? AND line_kind = ?", res.Mid, "src1", model.LineKindPlay).
		Order("group_index ASC").
		Find(&syncedBack).Error; err != nil {
		t.Fatal(err)
	}
	if len(syncedBack) != 1 || syncedBack[0].GroupName != "量子线" {
		t.Fatalf("expected re-enabling autoSync to restore 量子线, got %+v", syncedBack)
	}
}

func TestImportFilm_InitialAutoSyncFalsePreservedOnCreate(t *testing.T) {
	seedCrossImportEnv(t)
	srv := new(FilmService)
	ctx := context.Background()

	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
	})

	if err := db.Mdb.Create(&model.MovieSourceMapping{
		GlobalMid: 888, SourceId: "src2", SourceMid: 50888,
	}).Error; err != nil {
		t.Fatal(err)
	}

	autoOff := false
	res, err := srv.ImportFilm(ctx, FilmImportReq{
		ExpectedPrimaryId: "src1",
		SourceId:          "src2",
		SourceMid:         888,
		Cid:               11,
		AutoSync:          &autoOff,
		CustomLines: []FilmImportCustomLine{
			{Name: "首次手改线", Links: []model.MovieUrlInfo{{Episode: "正片", Link: "https://manual.test/first.m3u8"}}},
		},
	})
	if err != nil || !res.Imported || res.Mid <= 0 {
		t.Fatalf("import with autoSync=false failed: res=%+v err=%v", res, err)
	}

	imported, err := FindFilmIndex(res.Mid)
	if err != nil {
		t.Fatalf("load imported film: %v", err)
	}
	if imported.ImportAutoSync {
		t.Fatalf("expected import_auto_sync=false persisted on create, got true")
	}

	src2 := sourcecatalog.FindCollectSourceById("src2")
	if _, err := writer.SaveCollectedPeerDetails(ctx, src2, 1, []model.MovieDetail{
		{
			Id:       50888,
			Cid:      21,
			Name:     "跨站动作大片",
			PlayFrom: []string{"量子线"},
			PlayList: [][]model.MovieUrlInfo{{
				{Episode: "第1集", Link: "https://old.cdn.test/888-1.m3u8"},
				{Episode: "第2集", Link: "https://old.cdn.test/888-2.m3u8"},
			}},
			MovieDescriptor: model.MovieDescriptor{UpdateTime: "2026-12-07 15:00:00"},
		},
	}); err != nil {
		t.Fatalf("origin collect failed: %v", err)
	}

	var lines []model.FilmSourcePlaylist
	if err := db.Mdb.Where("mid = ? AND source_id = ? AND line_kind = ?", res.Mid, "src1", model.LineKindPlay).Find(&lines).Error; err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || lines[0].GroupName != "首次手改线" {
		t.Fatalf("expected custom line preserved when initial autoSync=false, got %+v", lines)
	}
}

func TestPreviewFilmImport_MissingYearNameMatchIsConflict(t *testing.T) {
	seedCrossImportEnv(t)
	srv := new(FilmService)
	ctx := context.Background()

	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
	})

	seedFilm := func(mid int64, sourceID string, pid, cid int64, catKey, cName, name string, year, dbID int64) {
		t.Helper()
		if err := db.Mdb.Create(&model.FilmIndex{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: mid, FirstSourceId: sourceID, DbId: dbID},
			FilmIndexCategory: model.FilmIndexCategory{
				Pid: pid, Cid: cid, CName: cName,
				CategoryKey: catKey, RootCategoryKey: catKey,
			},
			FilmIndexContent: model.FilmIndexContent{Name: name, Year: year, Remarks: "HD"},
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Mdb.Create(&model.FilmSourcePlaylist{
			Mid: mid, SourceId: sourceID, LineKind: model.LineKindPlay, GroupIndex: 0,
			GroupName: "默认线", EpisodeCount: 1, LastEpisode: "HD",
			Content: `[{"episode":"HD","link":"https://cdn.test/play.m3u8"}]`,
		}).Error; err != nil {
			t.Fatal(err)
		}
		for _, k := range shared.BuildMovieMatchKeysWithCategory(dbID, name, pid) {
			if err := db.Mdb.Create(&model.MovieMatchKey{Mid: mid, MatchKey: k}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}

	// 1. 目标站存在隐藏分类(cid=102)且无年份(year=0)的同名影片；来源片有明确年份(2024)，应判为 conflict 而非 exact
	seedFilm(2001, "src1", 100, 102, "source:src1:12", "福利片", "同名测试片", 0, 0)
	seedFilm(2002, "src2", 100, 101, "source:src2:21", "动作片", "同名测试片", 2024, 0)

	previewA, err := srv.PreviewFilmImport(ctx, "src2", 2002, "src1")
	if err != nil {
		t.Fatalf("previewA failed: %v", err)
	}
	if len(previewA.Duplicates) != 1 || previewA.Duplicates[0].Mid != 2001 ||
		previewA.Duplicates[0].MatchLevel != "conflict" || previewA.Duplicates[0].Visible {
		t.Fatalf("expected hidden year=0 duplicate to be conflict(visible=false), got %+v", previewA.Duplicates)
	}

	// 2. 来源片缺年份(year=0)、目标站同名片有年份(2024)且无 db_id 匹配，也应判为 conflict
	seedFilm(2003, "src1", 100, 101, "source:src1:11", "动作片", "无年份来源片", 2024, 0)
	seedFilm(2004, "src2", 100, 101, "source:src2:21", "动作片", "无年份来源片", 0, 0)

	previewB, err := srv.PreviewFilmImport(ctx, "src2", 2004, "src1")
	if err != nil {
		t.Fatalf("previewB failed: %v", err)
	}
	if len(previewB.Duplicates) != 1 || previewB.Duplicates[0].Mid != 2003 || previewB.Duplicates[0].MatchLevel != "conflict" {
		t.Fatalf("expected source year=0 duplicate to be conflict, got %+v", previewB.Duplicates)
	}

	// 3. 双方年份均非 0 且相等时仍为 exact
	seedFilm(2005, "src1", 100, 101, "source:src1:11", "动作片", "同年份精确片", 2024, 0)
	seedFilm(2006, "src2", 100, 101, "source:src2:21", "动作片", "同年份精确片", 2024, 0)

	previewC, err := srv.PreviewFilmImport(ctx, "src2", 2006, "src1")
	if err != nil {
		t.Fatalf("previewC failed: %v", err)
	}
	if len(previewC.Duplicates) != 1 || previewC.Duplicates[0].Mid != 2005 || previewC.Duplicates[0].MatchLevel != "exact" {
		t.Fatalf("expected same non-zero year duplicate to be exact, got %+v", previewC.Duplicates)
	}

	// 4. 缺年份但 db_id 相同仍为 exact
	seedFilm(2007, "src1", 100, 101, "source:src1:11", "动作片", "豆瓣精准片", 0, 998877)
	seedFilm(2008, "src2", 100, 101, "source:src2:21", "动作片", "豆瓣精准片", 2024, 998877)

	previewD, err := srv.PreviewFilmImport(ctx, "src2", 2008, "src1")
	if err != nil {
		t.Fatalf("previewD failed: %v", err)
	}
	if len(previewD.Duplicates) != 1 || previewD.Duplicates[0].Mid != 2007 || previewD.Duplicates[0].MatchLevel != "exact" {
		t.Fatalf("expected matching db_id without year to remain exact, got %+v", previewD.Duplicates)
	}
}

func TestCrossImportedFilm_AutoSyncSurvivesPrimarySwitch(t *testing.T) {
	seedCrossImportEnv(t)
	srv := new(FilmService)
	ctx := context.Background()

	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
	})

	if err := db.Mdb.Create(&model.FilmSource{
		Id: "src4", Name: "新主站四", Uri: "http://src4.test", State: true, Sort: 3,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := sourcecatalog.RefreshCollectSourceCatalog(); err != nil {
		t.Fatal(err)
	}
	if err := sourcecatalog.SetPrimarySourceID("src1"); err != nil {
		t.Fatal(err)
	}

	if err := db.Mdb.Create(&model.MovieSourceMapping{GlobalMid: 888, SourceId: "src2", SourceMid: 50888}).Error; err != nil {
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

	// 1. 切换主站到第三方站点 src4 后，src2 采集更新仍应追更旧主站 src1 名下的导入影片
	if err := sourcecatalog.SetPrimarySourceID("src4"); err != nil {
		t.Fatalf("switch primary to src4 failed: %v", err)
	}
	src2 := sourcecatalog.FindCollectSourceById("src2")
	midsOut, err := writer.SaveCollectedPeerDetails(ctx, src2, 1, []model.MovieDetail{
		{
			Id:       50888,
			Cid:      21,
			Name:     "跨站动作大片",
			PlayFrom: []string{"量子线"},
			PlayList: [][]model.MovieUrlInfo{{
				{Episode: "第1集", Link: "https://old.cdn.test/888-1.m3u8"},
				{Episode: "第2集", Link: "https://old.cdn.test/888-2.m3u8"},
			}},
			MovieDescriptor: model.MovieDescriptor{UpdateTime: "2026-12-08 10:00:00"},
		},
	})
	if err != nil {
		t.Fatalf("peer collect after switch to src4 failed: %v", err)
	}
	if len(midsOut.SyncedPrimary) != 1 || midsOut.SyncedPrimary[0] != res.Mid {
		t.Fatalf("expected imported mid=%d synced after switch to src4, got %v", res.Mid, midsOut.SyncedPrimary)
	}
	var pl model.FilmSourcePlaylist
	if err := db.Mdb.Where("mid = ? AND source_id = ? AND line_kind = ?", res.Mid, "src1", model.LineKindPlay).First(&pl).Error; err != nil {
		t.Fatal(err)
	}
	if pl.EpisodeCount != 2 || pl.LastEpisode != "第2集" {
		t.Fatalf("expected 2 episodes on original primary src1, got %+v", pl)
	}

	// 2. 即使把源站 src2 本身切为当前主站，src2 更新时仍应追更旧主站 src1 的导入档案
	if err := sourcecatalog.SetPrimarySourceID("src2"); err != nil {
		t.Fatalf("switch primary to src2 failed: %v", err)
	}
	midsOut2, err := writer.SaveCollectedPeerDetails(ctx, src2, 1, []model.MovieDetail{
		{
			Id:       50888,
			Cid:      21,
			Name:     "跨站动作大片",
			PlayFrom: []string{"量子线"},
			PlayList: [][]model.MovieUrlInfo{{
				{Episode: "第1集", Link: "https://old.cdn.test/888-1.m3u8"},
				{Episode: "第2集", Link: "https://old.cdn.test/888-2.m3u8"},
				{Episode: "第3集", Link: "https://old.cdn.test/888-3.m3u8"},
			}},
			MovieDescriptor: model.MovieDescriptor{UpdateTime: "2026-12-08 11:00:00"},
		},
	})
	if err != nil {
		t.Fatalf("peer collect after switch to origin src2 failed: %v", err)
	}
	if len(midsOut2.SyncedPrimary) != 1 || midsOut2.SyncedPrimary[0] != res.Mid {
		t.Fatalf("expected imported mid=%d synced when origin became primary, got %v", res.Mid, midsOut2.SyncedPrimary)
	}
	var idxRow model.FilmIndex
	if err := db.Mdb.Where("mid = ?", res.Mid).First(&idxRow).Error; err != nil {
		t.Fatal(err)
	}
	if idxRow.Remarks != "第3集" || idxRow.UpdateReason != "来源追更" {
		t.Fatalf("expected Remarks=第3集 and UpdateReason=来源追更 on src1 film, got %+v", idxRow)
	}
}

func TestCrossImportedFilm_OriginDeleteClearsTrackingButKeepsFilm(t *testing.T) {
	seedCrossImportEnv(t)
	srv := new(FilmService)
	ctx := context.Background()

	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
	})

	if err := sourcecatalog.SetPrimarySourceID("src1"); err != nil {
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

	if _, err := catalog.CleanSourceDataBatched("src2"); err != nil {
		t.Fatalf("CleanSourceDataBatched src2 failed: %v", err)
	}
	if err := db.Mdb.Transaction(func(tx *gorm.DB) error {
		return catalog.AssertSourceDataCleanedTx(tx, "src2")
	}); err != nil {
		t.Fatalf("AssertSourceDataCleanedTx should pass after clean, got %v", err)
	}

	// src2 原片已清理，但 src1 上导入的档案与播放线路完整保留，且追随字段已被重置
	var originCount int64
	db.Mdb.Unscoped().Model(&model.FilmIndex{}).Where("mid = ?", 888).Count(&originCount)
	if originCount != 0 {
		t.Fatalf("expected origin film mid=888 deleted, count=%d", originCount)
	}

	imported, err := FindFilmIndex(res.Mid)
	if err != nil {
		t.Fatalf("expected imported film mid=%d preserved on src1, got err=%v", res.Mid, err)
	}
	if imported.ImportSourceId != "" || imported.ImportSourceMid != 0 || imported.ImportAutoSync || imported.ImportSyncLines != "" {
		t.Fatalf("expected cross-import tracking fields cleared, got %+v", imported)
	}

	var plCount int64
	db.Mdb.Model(&model.FilmSourcePlaylist{}).Where("mid = ? AND source_id = ?", res.Mid, "src1").Count(&plCount)
	if plCount == 0 {
		t.Fatalf("expected imported film playlists preserved on src1")
	}

	detailVo, _, err := srv.GetStoredFilmDetail(int(res.Mid))
	if err != nil {
		t.Fatalf("GetStoredFilmDetail failed: %v", err)
	}
	if detailVo.ImportSourceId != "" || detailVo.ImportSourceAvailable || detailVo.ImportAutoSync {
		t.Fatalf("expected detail response to drop deleted origin tracking, got %+v", detailVo)
	}

	// 验证删除来源站后：列表态 CanRefresh=false，且点击更新返回明确错误而不是悄然成功
	refreshMap, err := snapshot.ResolveRefreshableMIDs([]int64{res.Mid})
	if err != nil {
		t.Fatalf("ResolveRefreshableMIDs failed: %v", err)
	}
	if refreshMap[res.Mid] {
		t.Fatalf("expected CanRefresh=false after origin source deleted, got %v", refreshMap)
	}
	prevRefresh := OnRefreshFilms
	t.Cleanup(func() { OnRefreshFilms = prevRefresh })
	called := false
	OnRefreshFilms = func(_ []int64) { called = true }
	if err := srv.RefreshPrimaryFilms([]int64{res.Mid}, "src1"); err == nil {
		t.Fatalf("expected RefreshPrimaryFilms to reject film whose origin source was deleted")
	}
	if called {
		t.Fatalf("OnRefreshFilms must not fire when film has no available source")
	}
}
