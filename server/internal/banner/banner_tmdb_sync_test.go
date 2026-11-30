package banner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"server/internal/film/catalog"
	"server/internal/film/snapshot"
	"server/internal/model"
	"server/internal/sourcecatalog"
	"server/internal/taxonomy"
	"server/internal/tmdb"
)

func TestSyncSourceBanner_AutoEnrichesTMDB(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	if err := gdb.AutoMigrate(&model.TMDBConfigRecord{}, &model.ProxyConfigRecord{}, &model.SearchTagItem{}); err != nil {
		t.Fatalf("migrate extra tmdb tables: %v", err)
	}
	clearBannerTMDBStateForTest()
	snapshot.ClearActiveFilmReadModel()
	snapshot.ClearActiveSnapshotVersion()
	t.Cleanup(func() {
		clearBannerTMDBStateForTest()
		snapshot.ClearActiveFilmReadModel()
		snapshot.ClearActiveSnapshotVersion()
	})

	_ = gdb.Create(&model.PrimaryState{Id: 1, PrimarySourceId: "src1"}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1}).Error
	_ = gdb.Create(&model.Category{Id: 1, Pid: 0, Name: "电影", Show: true, Sort: 1}).Error
	_ = gdb.Create(&model.CategoryMapping{SourceId: "src1", SourceTypeId: 22, CategoryId: 1}).Error
	taxonomy.RefreshCategoryCache()
	catalog.MarkCategoryChanged()
	_ = sourcecatalog.RefreshCollectSourceCatalog()

	seedBannerFilm(t, gdb, 3001, "src1", 22, "自动轮播电影", 120)
	seedBannerFilm(t, gdb, 3002, "src1", 22, "已刮削库电影", 100)
	seedBannerFilm(t, gdb, 3003, "src1", 22, "冷门搜不到影片", 80)

	// 3002 模拟在片库已做过 TMDB 刮削。
	_ = gdb.Model(&model.FilmIndex{}).Where("mid = ?", 3002).Updates(map[string]any{
		"is_custom_picture":    true,
		"custom_picture_slide": "https://tmdb/3002-slide.jpg",
	}).Error
	_ = gdb.Create(&model.FilmTMDBScrape{Mid: 3002, TmdbID: 7002, MediaType: "movie"}).Error
	snapshot.ClearActiveFilmReadModel()

	var searchCalls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/movie":
			searchCalls.Add(1)
			q := r.URL.Query().Get("query")
			var results []model.RawTMDBItem
			if q == "自动轮播电影" {
				results = []model.RawTMDBItem{
					{
						ID:           7001,
						MediaType:    "movie",
						Title:        "自动轮播电影",
						ReleaseDate:  "2024-05-01",
						PosterPath:   "/p7001.jpg",
						BackdropPath: "/b7001.jpg",
						VoteAverage:  8.9,
					},
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		case "/movie/7001":
			_ = json.NewEncoder(w).Encode(model.TMDBDetailRaw{
				RawTMDBItem: model.RawTMDBItem{
					ID:           7001,
					MediaType:    "movie",
					Title:        "自动轮播电影",
					ReleaseDate:  "2024-05-01",
					PosterPath:   "/p7001.jpg",
					BackdropPath: "/b7001.jpg",
					VoteAverage:  8.9,
					Overview:     "自动刮削简介",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	defer tmdb.SetAPIBaseURLForTest(ts.URL)()

	if err := tmdb.SaveTMDBConfig(model.TMDBConfig{
		Enabled:     true,
		ApiKey:      "test-key",
		Language:    "zh-CN",
		ImageDomain: "https://image.tmdb.org/t/p",
	}); err != nil {
		t.Fatalf("save tmdb config: %v", err)
	}

	if err := saveBannerQuickConfigTx(gdb, "src1", &BannerQuickConfigView{
		Strategy:   "hot",
		Quotas:     []BannerQuota{{CategoryID: 22, Count: 3}},
		AutoSync:   true,
		AutoScrape: true,
	}); err != nil {
		t.Fatalf("save banner quick config: %v", err)
	}

	if _, err := BannerSvc.SyncSourceBanner(context.Background(), "src1"); err != nil {
		t.Fatalf("sync source banner: %v", err)
	}
	if !waitBannerTMDBIdleForTest(5 * time.Second) {
		t.Fatal("banner TMDB background worker did not finish in time")
	}

	// 3001 应完成 TMDB 刮削并回填 slot.tmdb_id=7001；3002 直接关联已有 7002；3003 搜索未命中。
	homeItems, err := BannerSvc.HomeBanners("src1")
	if err != nil {
		t.Fatalf("home banners: %v", err)
	}
	byMid := make(map[int64]model.Banner, len(homeItems))
	for _, b := range homeItems {
		byMid[b.Mid] = b
	}
	if b := byMid[3001]; !b.IsScraped || b.TmdbID != 7001 || b.PictureSlide != "https://image.tmdb.org/t/p/original/b7001.jpg" {
		t.Fatalf("expected 3001 enriched with TMDB slide and tmdbId, got %+v", b)
	}
	if b := byMid[3002]; !b.IsScraped || b.TmdbID != 7002 || b.PictureSlide != "https://tmdb/3002-slide.jpg" {
		t.Fatalf("expected 3002 linked to existing tmdbId=7002, got %+v", b)
	}
	if b := byMid[3003]; b.IsScraped || b.TmdbID != 0 {
		t.Fatalf("expected 3003 unmatched remain unscraped, got %+v", b)
	}

	// 再次执行补全：3001/3002 已有 tmdb_id，3003 在冷却期内，不应再发任何搜索请求。
	prevCalls := searchCalls.Load()
	stats := enrichBannerSlotsTMDB(context.Background(), "src1", []int64{3001, 3002, 3003})
	if searchCalls.Load() != prevCalls || stats.Skipped != 1 {
		t.Fatalf("expected cooldown to skip 3003 without extra HTTP calls, calls=%d->%d stats=%+v", prevCalls, searchCalls.Load(), stats)
	}
}

func TestAssembleBanners_UsesSlotTMDBIndependently(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	seedBannerFilm(t, gdb, 3002, "src1", 22, "已刮削库电影", 100)
	_ = gdb.Model(&model.FilmIndex{}).Where("mid = ?", 3002).Updates(map[string]any{
		"is_custom_picture":    true,
		"custom_picture_slide": "https://tmdb/3002-slide.jpg",
	}).Error
	_ = gdb.Create(&model.FilmTMDBScrape{Mid: 3002, TmdbID: 7002, MediaType: "movie"}).Error

	// 即使片库 film_tmdb_scrapes 已有记录，BannerSlot 本身 tmdb_id = 0 时不应继承为已刮削；
	// 仅当槽位自身记录了 tmdb_id > 0 时才判定为已刮削。
	items, err := AssembleBanners(context.Background(), []model.BannerSlot{
		{Id: "slot-unscraped", SourceId: "src1", Mid: 3002, Sort: 1, ImageMode: model.BannerImageFollow, TmdbID: 0},
		{Id: "slot-scraped", SourceId: "src1", Mid: 3002, Sort: 2, ImageMode: model.BannerImageFollow, TmdbID: 7002},
	}, false)
	if err != nil {
		t.Fatalf("assemble banners: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %+v", items)
	}
	if items[0].IsScraped || items[0].TmdbID != 0 {
		t.Fatalf("expected slot with tmdb_id=0 remain unscraped, got %+v", items[0])
	}
	if !items[1].IsScraped || items[1].TmdbID != 7002 || items[1].PictureSlide != "https://tmdb/3002-slide.jpg" {
		t.Fatalf("expected slot with tmdb_id=7002 marked scraped, got %+v", items[1])
	}
}

func TestManualBannerFlows_RespectIndependentAutoScrapeFlag(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	if err := gdb.AutoMigrate(&model.TMDBConfigRecord{}, &model.ProxyConfigRecord{}, &model.SearchTagItem{}); err != nil {
		t.Fatalf("migrate extra tmdb tables: %v", err)
	}
	clearBannerTMDBStateForTest()
	snapshot.ClearActiveFilmReadModel()
	snapshot.ClearActiveSnapshotVersion()
	t.Cleanup(func() {
		clearBannerTMDBStateForTest()
		snapshot.ClearActiveFilmReadModel()
		snapshot.ClearActiveSnapshotVersion()
	})

	_ = gdb.Create(&model.PrimaryState{Id: 1, PrimarySourceId: "src1"}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1}).Error
	_ = gdb.Create(&model.Category{Id: 1, Pid: 0, Name: "电影", Show: true, Sort: 1}).Error
	_ = gdb.Create(&model.CategoryMapping{SourceId: "src1", SourceTypeId: 22, CategoryId: 1}).Error
	taxonomy.RefreshCategoryCache()
	catalog.MarkCategoryChanged()
	_ = sourcecatalog.RefreshCollectSourceCatalog()

	seedBannerFilm(t, gdb, 4001, "src1", 22, "手动添加电影", 100)
	seedBannerFilm(t, gdb, 4002, "src1", 22, "手动换片电影", 90)
	seedBannerFilm(t, gdb, 4003, "src1", 22, "自定义图不覆盖电影", 80)

	var searchCalls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/movie":
			searchCalls.Add(1)
			q := r.URL.Query().Get("query")
			var results []model.RawTMDBItem
			switch q {
			case "手动添加电影":
				results = []model.RawTMDBItem{{ID: 8001, MediaType: "movie", Title: "手动添加电影", ReleaseDate: "2024-01-01", BackdropPath: "/b8001.jpg"}}
			case "手动换片电影":
				results = []model.RawTMDBItem{{ID: 8002, MediaType: "movie", Title: "手动换片电影", ReleaseDate: "2024-02-01", BackdropPath: "/b8002.jpg"}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		case "/movie/8001":
			_ = json.NewEncoder(w).Encode(model.TMDBDetailRaw{RawTMDBItem: model.RawTMDBItem{ID: 8001, MediaType: "movie", Title: "手动添加电影", ReleaseDate: "2024-01-01", BackdropPath: "/b8001.jpg"}})
		case "/movie/8002":
			_ = json.NewEncoder(w).Encode(model.TMDBDetailRaw{RawTMDBItem: model.RawTMDBItem{ID: 8002, MediaType: "movie", Title: "手动换片电影", ReleaseDate: "2024-02-01", BackdropPath: "/b8002.jpg"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	defer tmdb.SetAPIBaseURLForTest(ts.URL)()

	if err := tmdb.SaveTMDBConfig(model.TMDBConfig{Enabled: true, ApiKey: "test-key", Language: "zh-CN", ImageDomain: "https://image.tmdb.org/t/p"}); err != nil {
		t.Fatalf("save tmdb config: %v", err)
	}

	// 1. 默认 AutoScrape=false 时，PublishDeck 不触发 TMDB 刮削；自动模式下 Create 应被拒绝。
	off := false
	on := true
	mid4001 := int64(4001)
	mid4002 := int64(4002)
	mid4003 := int64(4003)
	customMode := model.BannerImageCustom
	customSlide := "https://manual/4003.jpg"
	initView, err := BannerSvc.List("src1")
	if err != nil {
		t.Fatalf("list initial banners: %v", err)
	}
	viewOff, err := BannerSvc.PublishDeckWithConfig("src1", initView.Revision, []BannerFields{
		{Mid: &mid4003, ImageMode: &customMode, Backdrop: &customSlide},
	}, &BannerQuickConfigInput{
		Strategy: "hot",
		Quotas:   []BannerQuota{{CategoryID: 22, Count: 1}},
		AutoSync: &off,
	})
	if err != nil {
		t.Fatalf("publish deck with autoScrape=false: %v", err)
	}
	if !waitBannerTMDBIdleForTest(2*time.Second) || searchCalls.Load() != 0 {
		t.Fatalf("expected no TMDB search when autoScrape=false, calls=%d", searchCalls.Load())
	}
	if _, err := BannerSvc.Create("src1", BannerFields{Mid: &mid4001}); !IsBannerUserError(err) {
		t.Fatalf("expected Create rejected in auto mode, got %v", err)
	}

	// 2. 开启手动排片模式：允许 Create，且无论全局 TMDB 是否启用都不触发自动刮削。
	manualCfg, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		ManualMode: &on,
		AutoScrape: &on,
	})
	if err != nil || !manualCfg.ManualMode {
		t.Fatalf("enable manualMode: cfg=%+v err=%v", manualCfg, err)
	}
	if _, err := BannerSvc.Create("src1", BannerFields{Mid: &mid4001}); err != nil {
		t.Fatalf("manual create in manualMode: %v", err)
	}
	if !waitBannerTMDBIdleForTest(2*time.Second) || searchCalls.Load() != 0 {
		t.Fatalf("expected Create not to auto-scrape in manualMode, calls=%d", searchCalls.Load())
	}
	if err := BannerSvc.Delete(viewOff.Items[0].Id, "src1"); err != nil {
		t.Fatalf("delete initial 4003: %v", err)
	}
	genManual, err := BannerSvc.Generate(context.Background(), BannerGenerateReq{SourceId: "src1"})
	if err != nil || len(genManual.Items) == 0 {
		t.Fatalf("expected Generate allowed in manualMode, got %+v err=%v", genManual, err)
	}
	if !waitBannerTMDBIdleForTest(2*time.Second) || searchCalls.Load() != 0 {
		t.Fatalf("expected Generate not to auto-scrape in manualMode, calls=%d", searchCalls.Load())
	}
	createdCustom, err := BannerSvc.Create("src1", BannerFields{Mid: &mid4003, ImageMode: &customMode, Backdrop: &customSlide})
	if err != nil {
		t.Fatalf("create custom 4003 in manualMode: %v", err)
	}
	if createdCustom.IsScraped || createdCustom.TmdbID != 0 || createdCustom.PictureSlide != customSlide {
		t.Fatalf("expected custom slot 4003 untouched in manualMode, got %+v", createdCustom)
	}

	// 3. 切回自动排片（不改变 AutoSync=false，且 AutoScrape=true）：立即重排并补全 4001，换片 4002 即时刮削。
	updatedCfg, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		ManualMode: &off,
		AutoScrape: &on,
	})
	if err != nil {
		t.Fatalf("switch back to auto mode: %v", err)
	}
	if updatedCfg.ManualMode || updatedCfg.AutoSync || !updatedCfg.AutoScrape {
		t.Fatalf("expected manualMode=false, autoSync=false, autoScrape=true, got %+v", updatedCfg)
	}
	if !waitBannerTMDBIdleForTest(5 * time.Second) {
		t.Fatal("worker timeout after enabling autoScrape")
	}

	listAfterEnable, err := BannerSvc.List("src1")
	if err != nil {
		t.Fatalf("list after enable: %v", err)
	}
	var slot4001ID string
	for _, it := range listAfterEnable.Items {
		if it.Mid == 4001 {
			slot4001ID = it.Id
			if !it.IsScraped || it.TmdbID != 8001 || it.PictureSlide != "https://image.tmdb.org/t/p/original/b8001.jpg" {
				t.Fatalf("expected 4001 auto scraped after switch back, got %+v", it)
			}
		}
	}
	if slot4001ID == "" {
		t.Fatalf("missing slot for 4001 in %+v (prev %+v)", listAfterEnable.Items, viewOff.Items)
	}

	updatedItem, err := BannerSvc.Update(slot4001ID, "src1", BannerFields{Mid: &mid4002})
	if err != nil {
		t.Fatalf("auto-mode update mid to 4002: %v", err)
	}
	if !updatedItem.IsScraped || updatedItem.TmdbID != 8002 || updatedItem.PictureSlide != "https://image.tmdb.org/t/p/original/b8002.jpg" {
		t.Fatalf("expected Update return value synchronously enriched for 4002, got %+v", updatedItem)
	}

	// 4. 再次通过轮播设置全量保存 4 项配置，验证无参 Generate 一键排片在预览阶段即可即时返回已刮削结果。
	// 先清掉 4002 的刮削记录模拟全新未刮削电影进入一键排片预览。
	_ = gdb.Where("mid = ?", 4002).Delete(&model.FilmTMDBScrape{}).Error
	_ = gdb.Model(&model.FilmIndex{}).Where("mid = ?", 4002).Updates(map[string]any{
		"is_custom_picture":    false,
		"custom_picture_slide": "",
	}).Error

	latestStrategy := "latest"
	savedAll, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:   &latestStrategy,
		Quotas:     []BannerQuota{{CategoryID: 22, Count: 1}},
		AutoSync:   &on,
		AutoScrape: &on,
	})
	if err != nil || savedAll.Strategy != "latest" || !savedAll.AutoSync || !savedAll.AutoScrape {
		t.Fatalf("expected SaveQuickSettings save all 4 fields, got %+v err=%v", savedAll, err)
	}
	genNoParam, err := BannerSvc.Generate(context.Background(), BannerGenerateReq{SourceId: "src1"})
	if err != nil || genNoParam.Strategy != "latest" || len(genNoParam.Items) != 1 {
		t.Fatalf("expected Generate without params to use saved settings, got %+v err=%v", genNoParam, err)
	}
	if genItem := genNoParam.Items[0]; !genItem.IsScraped || genItem.TmdbID == 0 || genItem.PictureSlide == "" {
		t.Fatalf("expected Generate preview item synchronously enriched with TMDB, got %+v", genItem)
	}

	// 5. 发布一键排片（仅更新轮播）应保留独立的 AutoScrape=true 不被重置。
	curView, err := BannerSvc.List("src1")
	if err != nil {
		t.Fatalf("list before republish: %v", err)
	}
	repub, err := BannerSvc.PublishDeckWithConfig("src1", curView.Revision, []BannerFields{{Mid: &mid4002}}, &BannerQuickConfigInput{
		Strategy: "latest",
		Quotas:   []BannerQuota{{CategoryID: 22, Count: 1}},
		AutoSync: &on,
	})
	if err != nil {
		t.Fatalf("republish deck: %v", err)
	}
	if repub.QuickConfig == nil || !repub.QuickConfig.AutoScrape || !repub.QuickConfig.AutoSync {
		t.Fatalf("expected AutoScrape=true preserved across quick publish, got %+v", repub.QuickConfig)
	}
	if !waitBannerTMDBIdleForTest(5 * time.Second) {
		t.Fatal("worker timeout after republish deck")
	}
}

func TestFilterUnscraped_LinkageAndHomeDisplayFiltering(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	if err := gdb.AutoMigrate(&model.TMDBConfigRecord{}, &model.ProxyConfigRecord{}, &model.SearchTagItem{}); err != nil {
		t.Fatalf("migrate extra tmdb tables: %v", err)
	}
	clearBannerTMDBStateForTest()
	snapshot.ClearActiveFilmReadModel()
	snapshot.ClearActiveSnapshotVersion()
	t.Cleanup(func() {
		clearBannerTMDBStateForTest()
		snapshot.ClearActiveFilmReadModel()
		snapshot.ClearActiveSnapshotVersion()
	})

	_ = gdb.Create(&model.PrimaryState{Id: 1, PrimarySourceId: "src1"}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1}).Error
	_ = gdb.Create(&model.Category{Id: 1, Pid: 0, Name: "电影", Show: true, Sort: 1}).Error
	_ = gdb.Create(&model.CategoryMapping{SourceId: "src1", SourceTypeId: 22, CategoryId: 1}).Error
	taxonomy.RefreshCategoryCache()
	catalog.MarkCategoryChanged()
	_ = sourcecatalog.RefreshCollectSourceCatalog()

	seedBannerFilm(t, gdb, 5001, "src1", 22, "可刮削电影", 120)
	seedBannerFilm(t, gdb, 5002, "src1", 22, "未刮削影片", 100)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/movie":
			var results []model.RawTMDBItem
			if r.URL.Query().Get("query") == "可刮削电影" {
				results = []model.RawTMDBItem{{ID: 9001, MediaType: "movie", Title: "可刮削电影", ReleaseDate: "2024-03-01", BackdropPath: "/b9001.jpg"}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		case "/movie/9001":
			_ = json.NewEncoder(w).Encode(model.TMDBDetailRaw{RawTMDBItem: model.RawTMDBItem{ID: 9001, MediaType: "movie", Title: "可刮削电影", ReleaseDate: "2024-03-01", BackdropPath: "/b9001.jpg"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	defer tmdb.SetAPIBaseURLForTest(ts.URL)()

	if err := tmdb.SaveTMDBConfig(model.TMDBConfig{Enabled: true, ApiKey: "test-key", Language: "zh-CN", ImageDomain: "https://image.tmdb.org/t/p"}); err != nil {
		t.Fatalf("save tmdb config: %v", err)
	}

	on := true
	off := false
	hot := "hot"

	// 1. 未开启 AutoScrape 时，不允许开启 FilterUnscraped。
	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:        &hot,
		Quotas:          []BannerQuota{{CategoryID: 22, Count: 2}},
		AutoScrape:      &off,
		FilterUnscraped: &on,
	}); !IsBannerUserError(err) {
		t.Fatalf("expected user error when FilterUnscraped=true with AutoScrape=false, got %v", err)
	}

	// 2. 开启 AutoScrape + FilterUnscraped：保存设置后立即重排并只保留刮削成功的 5001；自动模式下禁止手动添加。
	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:        &hot,
		Quotas:          []BannerQuota{{CategoryID: 22, Count: 2}},
		AutoSync:        &on,
		AutoScrape:      &on,
		FilterUnscraped: &on,
	}); err != nil {
		t.Fatalf("save filter unscraped config: %v", err)
	}

	afterSave, err := BannerSvc.List("src1")
	if err != nil || len(afterSave.Items) != 1 || afterSave.Items[0].Mid != 5001 {
		t.Fatalf("expected SaveQuickSettings immediately rearrange and keep only 5001, got %+v err=%v", afterSave.Items, err)
	}
	mid5002 := int64(5002)
	if _, err := BannerSvc.Create("src1", BannerFields{Mid: &mid5002}); !IsBannerUserError(err) {
		t.Fatalf("expected Create rejected in auto mode, got %v", err)
	}

	// 兜底校验：即便库里残留未刮削槽位 5002，首页前台展示仍过滤掉 5002 只保留 5001。
	if err := CreateBannerSlot(&model.BannerSlot{
		Id:        "legacy-5002",
		SourceId:  "src1",
		Mid:       5002,
		ImageMode: model.BannerImageFollow,
	}); err != nil {
		t.Fatalf("seed legacy 5002 slot: %v", err)
	}
	homeItems, err := BannerSvc.HomeBanners("src1")
	if err != nil || len(homeItems) != 1 || homeItems[0].Mid != 5001 {
		t.Fatalf("expected HomeBanners filter unscraped and keep only 5001, got %+v err=%v", homeItems, err)
	}

	// 3. 一键排片预览同样只保留刮削成功的 5001。
	genRes, err := BannerSvc.Generate(context.Background(), BannerGenerateReq{SourceId: "src1"})
	if err != nil || len(genRes.Items) != 1 || genRes.Items[0].Mid != 5001 {
		t.Fatalf("expected Generate filter unscraped and return only 5001, got %+v err=%v", genRes.Items, err)
	}

	// 4. 模拟检索/采集完成后触发的 SyncAllAutoBanners 自动重排：同样只保留刮削成功的 5001。
	BannerSvc.SyncAllAutoBanners()
	afterAutoSync, err := BannerSvc.List("src1")
	if err != nil || len(afterAutoSync.Items) != 1 || afterAutoSync.Items[0].Mid != 5001 {
		t.Fatalf("expected SyncAllAutoBanners filter unscraped and persist only 5001, got %+v err=%v", afterAutoSync.Items, err)
	}

	// 5. 关闭 AutoScrape 时必须联动关闭 FilterUnscraped，且保存即重排恢复两部展示。
	updatedCfg, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{AutoScrape: &off})
	if err != nil || updatedCfg.AutoScrape || updatedCfg.FilterUnscraped {
		t.Fatalf("expected FilterUnscraped auto reset when AutoScrape disabled, got %+v err=%v", updatedCfg, err)
	}
	homeAll, err := BannerSvc.HomeBanners("src1")
	if err != nil || len(homeAll) != 2 {
		t.Fatalf("expected HomeBanners show all 2 immediately after disabling AutoScrape, got %+v err=%v", homeAll, err)
	}
}

func TestReplaceBannerSlotsAuto_PreservesNewlyScrapedTMDBID(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	seedBannerFilm(t, gdb, 6001, "src1", 22, "已有槽位电影A", 100)
	seedBannerFilm(t, gdb, 6002, "src1", 22, "新增槽位电影B", 90)

	if err := saveBannerQuickConfigTx(gdb, "src1", &BannerQuickConfigView{
		Strategy:   "hot",
		Quotas:     []BannerQuota{{CategoryID: 22, Count: 2}},
		AutoSync:   true,
		AutoScrape: true,
	}); err != nil {
		t.Fatalf("save banner quick config: %v", err)
	}

	if err := CreateBannerSlot(&model.BannerSlot{
		Id:        "slot-6001",
		SourceId:  "src1",
		Mid:       6001,
		Sort:      1,
		ImageMode: model.BannerImageFollow,
		TmdbID:    0,
	}); err != nil {
		t.Fatalf("create initial slot: %v", err)
	}

	// 1. 顺序和片单相同（sameBannerMidOrder == true），也应回填新刮削出的 TmdbID=9101。
	changed, err := ReplaceBannerSlotsAuto(context.Background(), "src1", []model.BannerSlot{
		{Id: "tmp-1", SourceId: "src1", Mid: 6001, Sort: 1, ImageMode: model.BannerImageFollow, TmdbID: 9101},
	}, time.Now())
	if err != nil {
		t.Fatalf("replace same order slots: %v", err)
	}
	if changed {
		t.Fatalf("expected slotsChanged=false when order unchanged")
	}
	slots, err := ListBannerSlots("src1")
	if err != nil || len(slots) != 1 || slots[0].TmdbID != 9101 {
		t.Fatalf("expected same-order replace to backfill tmdb_id=9101, got %+v err=%v", slots, err)
	}

	// 2. 片单发生变化且已有槽位 TmdbID 被新值覆盖（先重置旧槽位 TmdbID=0 模拟首次刮削）。
	if err := gdb.Model(&model.BannerSlot{}).Where("id = ?", "slot-6001").Update("tmdb_id", 0).Error; err != nil {
		t.Fatalf("reset tmdb_id: %v", err)
	}
	changed, err = ReplaceBannerSlotsAuto(context.Background(), "src1", []model.BannerSlot{
		{Id: "new-1", SourceId: "src1", Mid: 6001, Sort: 1, ImageMode: model.BannerImageFollow, TmdbID: 9102},
		{Id: "new-2", SourceId: "src1", Mid: 6002, Sort: 2, ImageMode: model.BannerImageFollow, TmdbID: 9103},
	}, time.Now())
	if err != nil {
		t.Fatalf("replace changed order slots: %v", err)
	}
	if !changed {
		t.Fatalf("expected slotsChanged=true when order changed")
	}
	slots, err = ListBannerSlots("src1")
	if err != nil || len(slots) != 2 || slots[0].TmdbID != 9102 || slots[1].TmdbID != 9103 {
		t.Fatalf("expected changed-order replace to preserve newly scraped tmdb_id=9102/9103, got %+v err=%v", slots, err)
	}
}

func TestFilterUnscraped_PreservesCustomImageSlots(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	if err := gdb.AutoMigrate(&model.TMDBConfigRecord{}, &model.ProxyConfigRecord{}, &model.SearchTagItem{}); err != nil {
		t.Fatalf("migrate extra tmdb tables: %v", err)
	}
	seedBannerFilm(t, gdb, 6101, "src1", 22, "自定义图轮播", 100)
	seedBannerFilm(t, gdb, 6102, "src1", 22, "普通未刮削轮播", 90)

	// 全局 TMDB 未开启时，不允许开启 FilterUnscraped。
	on := true
	hot := "hot"
	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:        &hot,
		Quotas:          []BannerQuota{{CategoryID: 22, Count: 2}},
		AutoSync:        &on,
		AutoScrape:      &on,
		FilterUnscraped: &on,
	}); !IsBannerUserError(err) {
		t.Fatalf("expected user error when global TMDB is disabled, got %v", err)
	}

	if err := tmdb.SaveTMDBConfig(model.TMDBConfig{
		Enabled:     true,
		ApiKey:      "test-key",
		Language:    "zh-CN",
		ImageDomain: "https://image.tmdb.org/t/p",
	}); err != nil {
		t.Fatalf("save tmdb config: %v", err)
	}

	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:        &hot,
		Quotas:          []BannerQuota{{CategoryID: 22, Count: 2}},
		AutoSync:        &on,
		AutoScrape:      &on,
		FilterUnscraped: &on,
	}); err != nil {
		t.Fatalf("save quick settings: %v", err)
	}

	if err := CreateBannerSlot(&model.BannerSlot{
		Id:               "s1",
		SourceId:         "src1",
		Mid:              6101,
		ImageMode:        model.BannerImageCustom,
		BackdropOverride: "https://manual/6101-slide.jpg",
		TmdbID:           0,
	}); err != nil {
		t.Fatalf("create custom banner slot: %v", err)
	}
	if err := CreateBannerSlot(&model.BannerSlot{
		Id:        "s2",
		SourceId:  "src1",
		Mid:       6102,
		ImageMode: model.BannerImageFollow,
		TmdbID:    0,
	}); err != nil {
		t.Fatalf("create unscraped banner slot: %v", err)
	}

	filtered := filterScrapedSlots(context.Background(), []model.BannerSlot{
		{Id: "s1", SourceId: "src1", Mid: 6101, Sort: 1, ImageMode: model.BannerImageCustom, TmdbID: 0},
		{Id: "s2", SourceId: "src1", Mid: 6102, Sort: 2, ImageMode: model.BannerImageFollow, TmdbID: 0},
	})
	if len(filtered) != 1 || filtered[0].Mid != 6101 {
		t.Fatalf("expected filterScrapedSlots keep custom slot 6101, got %+v", filtered)
	}

	homeItems, err := BannerSvc.HomeBanners("src1")
	if err != nil || len(homeItems) != 1 || homeItems[0].Mid != 6101 {
		t.Fatalf("expected HomeBanners keep custom slot 6101 and filter 6102, got %+v err=%v", homeItems, err)
	}
}

func TestManualMode_IsolatesAutoSyncAndGlobalTMDB(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	if err := gdb.AutoMigrate(&model.TMDBConfigRecord{}, &model.ProxyConfigRecord{}, &model.SearchTagItem{}); err != nil {
		t.Fatalf("migrate extra tmdb tables: %v", err)
	}
	clearBannerTMDBStateForTest()
	snapshot.ClearActiveFilmReadModel()
	snapshot.ClearActiveSnapshotVersion()
	t.Cleanup(func() {
		clearBannerTMDBStateForTest()
		snapshot.ClearActiveFilmReadModel()
		snapshot.ClearActiveSnapshotVersion()
	})

	_ = gdb.Create(&model.PrimaryState{Id: 1, PrimarySourceId: "src1"}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src2", SourceTypeId: 22, RawName: "电影", Sort: 1}).Error
	_ = gdb.Create(&model.Category{Id: 1, Pid: 0, Name: "电影", Show: true, Sort: 1}).Error
	_ = gdb.Create(&model.CategoryMapping{SourceId: "src1", SourceTypeId: 22, CategoryId: 1}).Error
	_ = gdb.Create(&model.CategoryMapping{SourceId: "src2", SourceTypeId: 22, CategoryId: 1}).Error
	taxonomy.RefreshCategoryCache()
	catalog.MarkCategoryChanged()
	_ = sourcecatalog.RefreshCollectSourceCatalog()

	seedBannerFilm(t, gdb, 7001, "src1", 22, "手动站点保留片", 50)
	seedBannerFilm(t, gdb, 7002, "src1", 22, "手动站点高热新片", 300)
	seedBannerFilm(t, gdb, 7101, "src2", 22, "自动站点可刮削片", 200)

	var searchCalls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/movie":
			searchCalls.Add(1)
			q := r.URL.Query().Get("query")
			var results []model.RawTMDBItem
			switch q {
			case "自动站点可刮削片":
				results = []model.RawTMDBItem{{ID: 9701, MediaType: "movie", Title: "自动站点可刮削片", ReleaseDate: "2024-04-01", BackdropPath: "/b9701.jpg"}}
			case "手动站点高热新片":
				results = []model.RawTMDBItem{{ID: 9702, MediaType: "movie", Title: "手动站点高热新片", ReleaseDate: "2024-04-02", BackdropPath: "/b9702.jpg"}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		case "/movie/9701":
			_ = json.NewEncoder(w).Encode(model.TMDBDetailRaw{RawTMDBItem: model.RawTMDBItem{ID: 9701, MediaType: "movie", Title: "自动站点可刮削片", ReleaseDate: "2024-04-01", BackdropPath: "/b9701.jpg"}})
		case "/movie/9702":
			_ = json.NewEncoder(w).Encode(model.TMDBDetailRaw{RawTMDBItem: model.RawTMDBItem{ID: 9702, MediaType: "movie", Title: "手动站点高热新片", ReleaseDate: "2024-04-02", BackdropPath: "/b9702.jpg"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	defer tmdb.SetAPIBaseURLForTest(ts.URL)()

	if err := tmdb.SaveTMDBConfig(model.TMDBConfig{
		Enabled:     true,
		ApiKey:      "test-key",
		Language:    "zh-CN",
		ImageDomain: "https://image.tmdb.org/t/p",
	}); err != nil {
		t.Fatalf("save tmdb config: %v", err)
	}

	on := true
	off := false
	hot := "hot"

	// src1: 开启手动排片（并假设此前存过 AutoSync/AutoScrape/FilterUnscraped=true），手加 7001。
	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:        &hot,
		Quotas:          []BannerQuota{{CategoryID: 22, Count: 1}},
		ManualMode:      &off,
		AutoSync:        &on,
		AutoScrape:      &on,
		FilterUnscraped: &on,
	}); err != nil {
		t.Fatalf("seed src1 auto cfg: %v", err)
	}
	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		ManualMode: &on,
	}); err != nil {
		t.Fatalf("switch src1 to manual mode: %v", err)
	}
	if err := gdb.Where("source_id = ?", "src1").Delete(&model.BannerSlot{}).Error; err != nil {
		t.Fatalf("clear src1 slots: %v", err)
	}
	mid7001 := int64(7001)
	if _, err := BannerSvc.Create("src1", BannerFields{Mid: &mid7001}); err != nil {
		t.Fatalf("create 7001 in manual mode: %v", err)
	}

	// src2: 自动排片（AutoSync=false），开启 AutoScrape，先设为空。
	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src2", BannerQuickSettingsInput{
		Strategy:   &hot,
		Quotas:     []BannerQuota{{CategoryID: 22, Count: 1}},
		ManualMode: &off,
		AutoSync:   &off,
		AutoScrape: &on,
	}); err != nil {
		t.Fatalf("seed src2 auto cfg: %v", err)
	}
	if err := gdb.Where("source_id = ?", "src2").Delete(&model.BannerSlot{}).Error; err != nil {
		t.Fatalf("clear src2 slots: %v", err)
	}

	// 1. 手动模式不允许 SyncSourceBanner；但允许通过轮播设置更新策略/配额（不覆盖现有手动轮播）。
	if _, err := BannerSvc.SyncSourceBanner(context.Background(), "src1"); !IsBannerUserError(err) {
		t.Fatalf("expected SyncSourceBanner rejected in manual mode, got %v", err)
	}
	latest := "latest"
	if manualSaveCfg, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy: &latest,
		Quotas:   []BannerQuota{{CategoryID: 22, Count: 1}},
	}); err != nil || manualSaveCfg.Rearranged || manualSaveCfg.Strategy != "latest" {
		t.Fatalf("expected SaveQuickSettings in manualMode persist strategy without rearranging, got %+v err=%v", manualSaveCfg, err)
	}
	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy: &hot,
		Quotas:   []BannerQuota{{CategoryID: 22, Count: 1}},
	}); err != nil {
		t.Fatalf("restore hot strategy in manualMode: %v", err)
	}

	// 2. 触发全局批量重排（模拟系统 TMDB 配置更新）：src1 手动站点纹丝不动，src2 非手动站点重排并自动刮削。
	BannerSvc.SyncAllNonManualBanners()
	if !waitBannerTMDBIdleForTest(5 * time.Second) {
		t.Fatal("worker timeout")
	}

	src1Home, err := BannerSvc.HomeBanners("src1")
	if err != nil || len(src1Home) != 1 || src1Home[0].Mid != 7001 || src1Home[0].IsScraped {
		t.Fatalf("expected manual site src1 keep unscraped 7001 untouched, got %+v err=%v", src1Home, err)
	}
	src2List, err := BannerSvc.List("src2")
	if err != nil || len(src2List.Items) != 1 || src2List.Items[0].Mid != 7101 || !src2List.Items[0].IsScraped {
		t.Fatalf("expected non-manual site src2 rearranged & scraped, got %+v err=%v", src2List.Items, err)
	}

	// 3. src1 关闭手动排片切回自动排片：立即按配置重排为热度更高的 7002。
	resCfg, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{ManualMode: &off})
	if err != nil || resCfg.ManualMode || !resCfg.Rearranged {
		t.Fatalf("expected switch back to auto mode rearrange, got %+v err=%v", resCfg, err)
	}
	src1After, err := BannerSvc.List("src1")
	if err != nil || len(src1After.Items) != 1 || src1After.Items[0].Mid != 7002 {
		t.Fatalf("expected src1 rearranged to 7002, got %+v err=%v", src1After.Items, err)
	}
}

