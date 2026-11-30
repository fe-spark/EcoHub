package banner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"server/internal/film/catalog"
	"server/internal/film/snapshot"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/sourcecatalog"
	"server/internal/taxonomy"
	"server/internal/testutil"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestBannerDoubanConfig_PublishSyncAndAutoRearrange(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis run: %v", err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	gdb := setupBannerSvcDB(t)
	db.Rdb = rdb
	snapshot.ClearActiveFilmReadModel()
	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
	})

	_ = gdb.Create(&[]model.SourceCategory{
		{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1},
	}).Error
	_ = gdb.Create(&[]model.Category{
		{Id: 1, Pid: 0, Name: "电影", Show: true, Sort: 1},
	}).Error
	_ = gdb.Create(&[]model.CategoryMapping{
		{SourceId: "src1", SourceTypeId: 22, CategoryId: 1},
	}).Error
	taxonomy.RefreshCategoryCache()
	catalog.MarkCategoryChanged()
	_ = sourcecatalog.RefreshCollectSourceCatalog()

	// 初始片库只有第 2 名的影片 102
	seedBannerFilm(t, gdb, 102, "src1", 22, "豆瓣榜二电影", 80)

	rawBundle := `{"buckets":[{"key":"movie_showing","title":"院线热映","mediaKind":"movie","entries":[{"doubanId":0,"title":"豆瓣榜一电影","year":2024,"rate":"9.1"},{"doubanId":0,"title":"豆瓣榜二电影","year":2024,"rate":"8.5"}]}],"updatedAt":1700000000}`
	if err := rdb.Set(context.Background(), "EcoHub:Home:HotCharts:Raw:v1", rawBundle, 0).Err(); err != nil {
		t.Fatal(err)
	}

	// 1. 一键排片并发布豆瓣配置（配额 2 部，默认自动重排）
	genRes, err := BannerSvc.Generate(context.Background(), BannerGenerateReq{
		SourceId: "src1",
		Strategy: "douban",
		Quotas:   []BannerQuota{{CategoryID: 22, Count: 2}},
	})
	if err != nil {
		t.Fatalf("generate douban: %v", err)
	}
	if fmt.Sprint(bannerMidList(genRes.Items)) != "[102]" {
		t.Fatalf("initial douban generate want [102], got %v", bannerMidList(genRes.Items))
	}

	pubView, err := BannerSvc.PublishDeckWithConfig(
		"src1",
		genRes.Revision,
		[]BannerFields{{
			Mid:       i64Ptr(102),
			ImageMode: strPtr(model.BannerImageCustom),
			Backdrop:  strPtr("http://custom-slide/102.jpg"),
			TmdbID:    i64Ptr(900102),
		}},
		&BannerQuickConfigInput{
			Strategy: "douban",
			Quotas:   []BannerQuota{{CategoryID: 22, Count: 2}},
		},
	)
	if err != nil {
		t.Fatalf("publish with config: %v", err)
	}
	if pubView.QuickConfig == nil || pubView.QuickConfig.Strategy != "douban" || !pubView.QuickConfig.AutoSync {
		t.Fatalf("expected persisted douban autoSync config, got %+v", pubView.QuickConfig)
	}

	// 2. 模拟新采集入库榜一影片 101 并封口检索模型，触发采集完成自动重排
	seedBannerFilm(t, gdb, 101, "src1", 22, "豆瓣榜一电影", 120)
	snapshot.ClearActiveFilmReadModel()
	BannerSvc.SyncAllAutoBanners()

	afterSync, err := BannerSvc.List("src1")
	if err != nil {
		t.Fatalf("list after auto sync: %v", err)
	}
	if fmt.Sprint(bannerMidList(afterSync.Items)) != "[101 102]" {
		t.Fatalf("expected [101 102] after auto rearrange, got %v", bannerMidList(afterSync.Items))
	}
	// 原有影片 102 的自定义横图与 TMDB 标记应保留
	if afterSync.Items[1].ImageMode != model.BannerImageCustom ||
		afterSync.Items[1].PictureSlide != "http://custom-slide/102.jpg" ||
		afterSync.Items[1].TmdbID != 900102 {
		t.Fatalf("expected custom overrides preserved for mid=102, got %+v", afterSync.Items[1])
	}

	// 3. 关闭自动重排后，新采集入库不再自动覆盖
	off := false
	cfgView, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{AutoSync: &off})
	if err != nil || cfgView.AutoSync {
		t.Fatalf("disable auto sync failed: cfg=%+v err=%v", cfgView, err)
	}
	if err := BannerSvc.Delete(afterSync.Items[0].Id, "src1"); err != nil {
		t.Fatalf("delete first item: %v", err)
	}
	BannerSvc.SyncAllAutoBanners()
	stillOne, _ := BannerSvc.List("src1")
	if fmt.Sprint(bannerMidList(stillOne.Items)) != "[102]" {
		t.Fatalf("auto sync disabled should not rearrange, got %v", bannerMidList(stillOne.Items))
	}

	// 4. 手动通过 Handler 触发立即按豆瓣重排 & 开关接口
	h := &BannerHandler{}
	c, w := testutil.NewJSONContext(http.MethodPost, "/api/manage/banners/sync", `{"sourceId":"src1"}`)
	h.BannerSync(c)
	resp := testutil.DecodeResponse(t, w)
	if resp.Code != dto.SUCCESS {
		t.Fatalf("BannerSync failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	var syncRes BannerSyncResult
	raw, _ := json.Marshal(resp.Data)
	_ = json.Unmarshal(raw, &syncRes)
	if syncRes.MatchedCount != 2 || fmt.Sprint(bannerMidList(syncRes.View.Items)) != "[101 102]" {
		t.Fatalf("manual BannerSync mismatch: %+v", syncRes)
	}

	c, w = testutil.NewJSONContext(http.MethodPatch, "/api/manage/banners/quick-config", `{"sourceId":"src1","strategy":"douban","quotas":[{"categoryId":22,"count":2}],"autoSync":true,"autoScrape":false}`)
	h.BannerQuickConfigUpdate(c)
	if r := testutil.DecodeResponse(t, w); r.Code != dto.SUCCESS {
		t.Fatalf("BannerQuickConfigUpdate failed: code=%d msg=%s", r.Code, r.Msg)
	}
	if !waitSourceBannerSyncIdleForTest(3 * time.Second) {
		t.Fatal("async banner sync worker did not finish in time")
	}

	c, w = testutil.NewJSONContext(http.MethodPost, "/api/manage/banners/generate", `{"sourceId":"src1"}`)
	h.BannerGenerate(c)
	if r := testutil.DecodeResponse(t, w); r.Code != dto.SUCCESS {
		t.Fatalf("BannerGenerate without params failed: code=%d msg=%s", r.Code, r.Msg)
	}

	// 5. 切换为最热排片策略发布后，默认同样开启采集后自动重排，新入库更高热度影片后自动重排
	cur, _ := BannerSvc.List("src1")
	if _, err := BannerSvc.PublishDeckWithConfig(
		"src1",
		cur.Revision,
		[]BannerFields{{Mid: i64Ptr(102)}},
		&BannerQuickConfigInput{
			Strategy: "hot",
			Quotas:   []BannerQuota{{CategoryID: 22, Count: 1}},
		},
	); err != nil {
		t.Fatalf("publish hot config: %v", err)
	}
	afterHotPub, _ := BannerSvc.List("src1")
	if afterHotPub.QuickConfig == nil || afterHotPub.QuickConfig.Strategy != "hot" || !afterHotPub.QuickConfig.AutoSync {
		t.Fatalf("hot strategy should default autoSync=true: %+v", afterHotPub.QuickConfig)
	}
	seedBannerFilm(t, gdb, 103, "src1", 22, "高热新入库电影", 999)
	snapshot.ClearActiveFilmReadModel()
	BannerSvc.SyncAllAutoBanners()
	afterHotSync, _ := BannerSvc.List("src1")
	if fmt.Sprint(bannerMidList(afterHotSync.Items)) != "[103]" {
		t.Fatalf("hot strategy auto rearrange expected [103], got %v", bannerMidList(afterHotSync.Items))
	}

	// 6. 显式传入 autoSync=false 发布后，采集不再自动覆盖
	boolFalse := false
	if _, err := BannerSvc.PublishDeckWithConfig(
		"src1",
		afterHotSync.Revision,
		[]BannerFields{{Mid: i64Ptr(102)}},
		&BannerQuickConfigInput{
			Strategy: "latest",
			Quotas:   []BannerQuota{{CategoryID: 22, Count: 1}},
			AutoSync: &boolFalse,
		},
	); err != nil {
		t.Fatalf("publish latest manual config: %v", err)
	}
	seedBannerFilm(t, gdb, 104, "src1", 22, "最新入库电影", 2000)
	snapshot.ClearActiveFilmReadModel()
	BannerSvc.SyncAllAutoBanners()
	afterLatestManual, _ := BannerSvc.List("src1")
	if afterLatestManual.QuickConfig == nil || afterLatestManual.QuickConfig.Strategy != "latest" || afterLatestManual.QuickConfig.AutoSync {
		t.Fatalf("explicit autoSync=false must persist: %+v", afterLatestManual.QuickConfig)
	}
	if fmt.Sprint(bannerMidList(afterLatestManual.Items)) != "[102]" {
		t.Fatalf("manual autoSync=false should keep [102], got %v", bannerMidList(afterLatestManual.Items))
	}

	// 7. 清理采集站数据时同步清理排片配置
	if _, err := catalog.CascadeCleanSourceData("src1"); err != nil {
		t.Fatalf("cascade clean: %v", err)
	}
	var cfgCount int64
	gdb.Model(&model.BannerQuickConfig{}).Where("source_id = ?", "src1").Count(&cfgCount)
	if cfgCount != 0 {
		t.Fatalf("expected banner_quick_config cleaned for src1, got %d", cfgCount)
	}
}

func TestEnsureDefaultPrimaryBannerConfig_InitializesDoubanAndRespectsExisting(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis run: %v", err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	gdb := setupBannerSvcDB(t)
	db.Rdb = rdb
	snapshot.ClearActiveFilmReadModel()
	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
	})

	_ = gdb.Create(&[]model.SourceCategory{
		{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1},
		{SourceId: "src1", SourceTypeId: 23, RawName: "剧集", Sort: 2},
	}).Error
	_ = gdb.Create(&[]model.Category{
		{Id: 1, Pid: 0, Name: "电影", Show: true, Sort: 1},
		{Id: 2, Pid: 0, Name: "剧集", Show: true, Sort: 2},
	}).Error
	_ = gdb.Create(&[]model.CategoryMapping{
		{SourceId: "src1", SourceTypeId: 22, CategoryId: 1},
		{SourceId: "src1", SourceTypeId: 23, CategoryId: 2},
	}).Error
	taxonomy.RefreshCategoryCache()
	catalog.MarkCategoryChanged()
	_ = sourcecatalog.RefreshCollectSourceCatalog()

	seedBannerFilm(t, gdb, 201, "src1", 22, "豆瓣默认电影", 100)
	seedBannerFilm(t, gdb, 202, "src1", 23, "豆瓣默认剧集", 90)

	rawBundle := `{"buckets":[{"key":"movie_showing","title":"院线热映","mediaKind":"movie","entries":[{"doubanId":0,"title":"豆瓣默认电影","year":2024,"rate":"8.8"}]},{"key":"tv_hot","title":"热门剧集","mediaKind":"tv","entries":[{"doubanId":0,"title":"豆瓣默认剧集","year":2024,"rate":"8.6"}]}],"updatedAt":1700000000}`
	if err := rdb.Set(context.Background(), "EcoHub:Home:HotCharts:Raw:v1", rawBundle, 0).Err(); err != nil {
		t.Fatal(err)
	}

	// 1. 无配置且无轮播时，按主站可见一级分类初始化默认豆瓣配置并自动重排
	if err := BannerSvc.EnsureDefaultPrimaryBannerConfig(context.Background()); err != nil {
		t.Fatalf("ensure default config: %v", err)
	}
	BannerSvc.SyncAllAutoBanners()

	view, err := BannerSvc.List("src1")
	if err != nil {
		t.Fatalf("list after default init: %v", err)
	}
	if view.QuickConfig == nil || view.QuickConfig.Strategy != "douban" || !view.QuickConfig.AutoSync {
		t.Fatalf("expected default douban autoSync config, got %+v", view.QuickConfig)
	}
	if len(view.QuickConfig.Quotas) != 2 || view.QuickConfig.Quotas[0].Count != 1 || view.QuickConfig.Quotas[1].Count != 1 {
		t.Fatalf("expected 1 quota per visible root category, got %+v", view.QuickConfig.Quotas)
	}
	if fmt.Sprint(bannerMidList(view.Items)) != "[201 202]" {
		t.Fatalf("expected [201 202] banners after default init+sync, got %v", bannerMidList(view.Items))
	}

	// 2. 已有手动轮播且无 quickConfig 时，不得覆盖已有轮播
	gdb.Where("source_id = ?", "src1").Delete(&model.BannerQuickConfig{})
	if err := BannerSvc.EnsureDefaultPrimaryBannerConfig(context.Background()); err != nil {
		t.Fatalf("ensure with existing slots: %v", err)
	}
	cfgAfter, err := GetBannerQuickConfig(context.Background(), "src1")
	if err != nil || cfgAfter != nil {
		t.Fatalf("should not create quickConfig when manual slots already exist: cfg=%+v err=%v", cfgAfter, err)
	}
}

func TestReplaceBannerSlotsAuto_GuardRejectsStaleConfig(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	_ = gdb.Create(&[]model.SourceCategory{
		{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1},
	}).Error
	seedBannerFilm(t, gdb, 301, "src1", 22, "旧片", 100)
	seedBannerFilm(t, gdb, 302, "src1", 22, "新片", 200)

	// 1. 发布初始豆瓣配置，记录初始 ConfigVersion
	cur, _ := BannerSvc.List("src1")
	if _, err := BannerSvc.PublishDeckWithConfig(
		"src1",
		cur.Revision,
		[]BannerFields{{Mid: i64Ptr(301)}},
		&BannerQuickConfigInput{
			Strategy: "douban",
			Quotas:   []BannerQuota{{CategoryID: 22, Count: 1}},
		},
	); err != nil {
		t.Fatalf("initial publish: %v", err)
	}
	cfg1, err := GetBannerQuickConfig(context.Background(), "src1")
	if err != nil || cfg1 == nil {
		t.Fatalf("load config: %v", err)
	}
	staleGuard := &BannerAutoSyncGuard{
		ExpectedStrategy: cfg1.Strategy,
		ExpectedVersion:  cfg1.ConfigVersion,
		RequireAutoSync:  true,
	}
	staleSlots := []model.BannerSlot{
		{Id: "stale-302", SourceId: "src1", Mid: 302, Sort: 1, ImageMode: model.BannerImageFollow},
	}

	// 2. 模拟重排耗时窗口内管理员关闭自动重排：滞后写入必须被拒绝
	disableAutoSync := false
	if _, err := BannerSvc.SaveQuickSettings(context.Background(), "src1", BannerQuickSettingsInput{AutoSync: &disableAutoSync}); err != nil {
		t.Fatalf("disable auto sync: %v", err)
	}
	changed, err := ReplaceBannerSlotsAuto(context.Background(), "src1", staleSlots, time.Now(), staleGuard)
	if !errors.Is(err, ErrBannerAutoSyncStale) || changed {
		t.Fatalf("expected ErrBannerAutoSyncStale when autoSync disabled, got changed=%v err=%v", changed, err)
	}
	afterDisable, _ := BannerSvc.List("src1")
	if fmt.Sprint(bannerMidList(afterDisable.Items)) != "[301]" {
		t.Fatalf("stale sync must not overwrite [301], got %v", bannerMidList(afterDisable.Items))
	}

	// 3. 模拟管理员重排期间发布全新策略配置：旧版本号写入同样被拒绝
	if _, err := BannerSvc.PublishDeckWithConfig(
		"src1",
		afterDisable.Revision,
		[]BannerFields{{Mid: i64Ptr(301)}},
		&BannerQuickConfigInput{
			Strategy: "douban",
			Quotas:   []BannerQuota{{CategoryID: 22, Count: 1}},
		},
	); err != nil {
		t.Fatalf("republish douban: %v", err)
	}
	changed, err = ReplaceBannerSlotsAuto(context.Background(), "src1", staleSlots, time.Now(), staleGuard)
	if !errors.Is(err, ErrBannerAutoSyncStale) || changed {
		t.Fatalf("expected ErrBannerAutoSyncStale when config version bumped, got changed=%v err=%v", changed, err)
	}
}

func TestBannerSyncWithReset_ClearsOldSlotTMDBAndOverrides(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	_ = gdb.Create(&model.PrimaryState{Id: 1, PrimarySourceId: "src1"}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1}).Error
	seedBannerFilm(t, gdb, 401, "src1", 22, "重排重置测试电影", 100)

	if err := CreateBannerSlot(&model.BannerSlot{
		Id:               "old-401",
		SourceId:         "src1",
		Mid:              401,
		Sort:             1,
		ImageMode:        model.BannerImageCustom,
		BackdropOverride: "http://custom/401-slide.jpg",
		TmdbID:           8888,
	}); err != nil {
		t.Fatalf("seed old slot: %v", err)
	}

	hot := "hot"
	off := false
	if _, err := BannerSvc.SaveQuickSettingsOnly(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:   &hot,
		Quotas:     []BannerQuota{{CategoryID: 22, Count: 1}},
		ManualMode: &off,
		AutoScrape: &off,
	}); err != nil {
		t.Fatalf("save quick config: %v", err)
	}

	// 1. 普通增量重排（reset=false）：同片保持既有 TmdbID 与自定义覆盖。
	resInc, err := BannerSvc.SyncSourceBanner(context.Background(), "src1")
	if err != nil || len(resInc.View.Items) != 1 || !resInc.View.Items[0].IsScraped || resInc.View.Items[0].TmdbID != 8888 {
		t.Fatalf("expected incremental sync preserve old tmdbId=8888, got %+v err=%v", resInc.View.Items, err)
	}

	// 2. 清空重排（reset=true）：即使片单顺序未变，也必须清空旧槽位 TmdbID 与自定义覆盖。
	h := &BannerHandler{}
	c, w := testutil.NewJSONContext(http.MethodPost, "/api/manage/banners/sync", `{"sourceId":"src1","async":true,"reset":true}`)
	h.BannerSync(c)
	if r := testutil.DecodeResponse(t, w); r.Code != dto.SUCCESS {
		t.Fatalf("BannerSync reset=true failed: code=%d msg=%s", r.Code, r.Msg)
	}
	if !waitSourceBannerSyncIdleForTest(3 * time.Second) {
		t.Fatal("async banner sync reset worker timeout")
	}

	afterReset, err := BannerSvc.List("src1")
	if err != nil || len(afterReset.Items) != 1 {
		t.Fatalf("list after reset: %+v err=%v", afterReset.Items, err)
	}
	item := afterReset.Items[0]
	if item.IsScraped || item.TmdbID != 0 || item.ImageMode != model.BannerImageFollow {
		t.Fatalf("expected reset sync clear tmdbId and overrides when autoScrape=false, got %+v", item)
	}
}
