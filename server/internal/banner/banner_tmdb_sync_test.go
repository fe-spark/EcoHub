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

func TestAssembleBanners_RecognizesFilmScrapeWhenSlotTMDBZero(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	seedBannerFilm(t, gdb, 3002, "src1", 22, "已刮削库电影", 100)
	_ = gdb.Model(&model.FilmIndex{}).Where("mid = ?", 3002).Updates(map[string]any{
		"is_custom_picture":    true,
		"custom_picture_slide": "https://tmdb/3002-slide.jpg",
	}).Error
	_ = gdb.Create(&model.FilmTMDBScrape{Mid: 3002, TmdbID: 7002, MediaType: "movie"}).Error

	// 即使 BannerSlot 本身 tmdb_id = 0，只要 film_tmdb_scrapes 有记录，组装结果也应标明已刮削并附带 tmdbId。
	items, err := AssembleBanners(context.Background(), []model.BannerSlot{
		{Id: "slot-3002", SourceId: "src1", Mid: 3002, Sort: 1, ImageMode: model.BannerImageFollow, TmdbID: 0},
	}, false)
	if err != nil {
		t.Fatalf("assemble banners: %v", err)
	}
	if len(items) != 1 || !items[0].IsScraped || items[0].TmdbID != 7002 || items[0].PictureSlide != "https://tmdb/3002-slide.jpg" {
		t.Fatalf("expected AssembleBanners to recognize film scrape, got %+v", items)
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

	// 1. 默认 AutoScrape=false 时，手动 PublishDeck 与 Create 均不得触发 TMDB 刮削。
	off := false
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

	if _, err := BannerSvc.Create("src1", BannerFields{Mid: &mid4001}); err != nil {
		t.Fatalf("manual create with autoScrape=false: %v", err)
	}
	if !waitBannerTMDBIdleForTest(2*time.Second) || searchCalls.Load() != 0 {
		t.Fatalf("expected Create not to scrape when autoScrape=false, calls=%d", searchCalls.Load())
	}

	// 2. 独立打开 AutoScrape=true（不改变 AutoSync=false）：已有未刮削槽位 4001 应立即补全，而 custom 模式 4003 应跳过。
	on := true
	updatedCfg, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{AutoScrape: &on})
	if err != nil {
		t.Fatalf("enable autoScrape independently: %v", err)
	}
	if updatedCfg.AutoSync || !updatedCfg.AutoScrape {
		t.Fatalf("expected autoSync remain false and autoScrape=true, got %+v", updatedCfg)
	}
	if !waitBannerTMDBIdleForTest(5 * time.Second) {
		t.Fatal("worker timeout after enabling autoScrape")
	}

	// 2. 手动编辑换片为 4002 时，返回结果应即时包含 4002 的刮削数据与横图，而 custom 槽位 4003 保持自定义不刮削。
	listAfterEnable, err := BannerSvc.List("src1")
	if err != nil {
		t.Fatalf("list after enable: %v", err)
	}
	var slot4001ID string
	for _, it := range listAfterEnable.Items {
		if it.Mid == 4001 {
			slot4001ID = it.Id
			if !it.IsScraped || it.TmdbID != 8001 || it.PictureSlide != "https://image.tmdb.org/t/p/original/b8001.jpg" {
				t.Fatalf("expected 4001 auto scraped on toggle, got %+v", it)
			}
		}
		if it.Mid == 4003 && (it.IsScraped || it.TmdbID != 0 || it.PictureSlide != customSlide) {
			t.Fatalf("expected custom slot 4003 untouched by auto scrape, got %+v", it)
		}
	}
	if slot4001ID == "" {
		t.Fatalf("missing slot for 4001 in %+v", viewOff.Items)
	}

	updatedItem, err := BannerSvc.Update(slot4001ID, "src1", BannerFields{Mid: &mid4002})
	if err != nil {
		t.Fatalf("manual update mid to 4002: %v", err)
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

	// 2. 开启 AutoScrape + FilterUnscraped：先手工写入一已刮削和一未刮削槽位。
	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:        &hot,
		Quotas:          []BannerQuota{{CategoryID: 22, Count: 2}},
		AutoSync:        &on,
		AutoScrape:      &on,
		FilterUnscraped: &on,
	}); err != nil {
		t.Fatalf("save filter unscraped config: %v", err)
	}

	mid5001 := int64(5001)
	mid5002 := int64(5002)
	if _, err := BannerSvc.Create("src1", BannerFields{Mid: &mid5001}); err != nil {
		t.Fatalf("create 5001: %v", err)
	}
	if _, err := BannerSvc.Create("src1", BannerFields{Mid: &mid5002}); err != nil {
		t.Fatalf("create 5002: %v", err)
	}

	// 后台管理列表保留两部便于管理；首页前台展示只保留刮削成功的 5001。
	adminList, err := BannerSvc.List("src1")
	if err != nil || len(adminList.Items) != 2 {
		t.Fatalf("expected admin list keep 2 slots, got %d err=%v", len(adminList.Items), err)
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

	// 5. 关闭 AutoScrape 时必须联动关闭 FilterUnscraped，再重排及首页展示恢复两部。
	updatedCfg, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{AutoScrape: &off})
	if err != nil || updatedCfg.AutoScrape || updatedCfg.FilterUnscraped {
		t.Fatalf("expected FilterUnscraped auto reset when AutoScrape disabled, got %+v err=%v", updatedCfg, err)
	}
	BannerSvc.SyncAllAutoBanners()
	homeAll, err := BannerSvc.HomeBanners("src1")
	if err != nil || len(homeAll) != 2 {
		t.Fatalf("expected HomeBanners show all 2 after disabling AutoScrape, got %+v err=%v", homeAll, err)
	}
}
