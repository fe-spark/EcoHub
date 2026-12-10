package query

import (
	"strings"
	"testing"
	"time"

	"server/internal/analytics/config"
	"server/internal/analytics/enrich"
	"server/internal/analytics/rollup"
	"server/internal/analytics/store"
	"server/internal/analytics/types"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/testutil"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func TestQueryDashboardAndHistoricalScopedActionsAndSources(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.AccessDailyStats{}, &model.AccessDailyTop{}, &model.FilmIndex{}, &model.Category{}, &model.FilmSource{}, &model.LiveSource{}, &model.LiveChannel{}); err != nil {
		t.Fatal(err)
	}
	gdb.Create(&model.LiveSource{ID: 1, Name: "启用直播源", Kind: "m3u", Enabled: true, Sort: 1})
	gdb.Create(&model.LiveSource{ID: 2, Name: "禁用直播源", Kind: "m3u", Enabled: true, Sort: 0})
	gdb.Model(&model.LiveSource{}).Where("id = ?", 2).Update("enabled", false)
	gdb.Create(&model.LiveChannel{
		SourceID:  2,
		GroupName: "已停用分组",
		Name:      "CCTV1",
		NormName:  "cctv1",
		Logo:      "https://example.com/disabled.png",
		StreamURL: "https://example.com/disabled.m3u8",
		Enabled:   true,
	})
	gdb.Create(&model.LiveChannel{
		SourceID:  1,
		GroupName: "央视频道",
		Name:      "CCTV1",
		NormName:  "cctv1",
		Logo:      "https://example.com/cctv1.png",
		StreamURL: "https://example.com/cctv1.m3u8",
		Enabled:   true,
	})
	gdb.Create(&model.FilmSource{Id: "src_a", Name: "线路A", State: true})
	gdb.Create(&model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{Mid: 301, FirstSourceId: "src_a"},
		FilmIndexCategory: model.FilmIndexCategory{CName: "科幻片"},
		FilmIndexContent:  model.FilmIndexContent{Name: "星际穿越"},
	})

	prevRdb, prevMdb := db.Rdb, db.Mdb
	db.Rdb, db.Mdb = rdb, gdb
	prevList := listCollectSources
	listCollectSources = func() ([]model.FilmSource, error) {
		var list []model.FilmSource
		err := gdb.Find(&list).Error
		return list, err
	}
	prevEnabled := config.IsEnabled()
	config.SetEnabled(true)
	ClearOverviewCache()
	enrich.ResetCachesForTest()
	t.Cleanup(func() {
		db.Rdb, db.Mdb = prevRdb, prevMdb
		listCollectSources = prevList
		config.SetEnabled(prevEnabled)
		ClearOverviewCache()
		enrich.ResetCachesForTest()
	})

	// 1. 写入今日数据并测 Dashboard（含 Web/App/TVBox 分端片源分布与分平台机型隔离）
	now := time.Now().In(time.Local)
	todayStr := now.Format("2006-01-02")
	store.WriteBatch([]*types.Event{
		{
			Ts:              now,
			Method:          "PAGE",
			Path:            "/play?id=301",
			Page:            "/play?id=301",
			Action:          types.ActionPlay,
			ClientType:      "web",
			Resource:        "301",
			PlayMember:      "301",
			CollectSourceId: "src_a",
			UVMember:        "u1",
		},
		{
			Ts:              now,
			Method:          "PAGE",
			Path:            "PlayPage",
			Page:            "PlayPage",
			Action:          types.ActionPlay,
			ClientType:      "android",
			DeviceModel:     "Pixel 9",
			Resource:        "301",
			PlayMember:      "301",
			CollectSourceId: "src_b",
			UVMember:        "u_and",
		},
		{
			Ts:            now,
			Method:        "PAGE",
			Path:          "/live",
			Page:          "/live",
			Action:        types.ActionLive,
			ClientType:    "web",
			Resource:      "CCTV1",
			ResourceTitle: "CCTV1",
			ResourceCat:   "央视频道",
			UVMember:      "u2",
		},
	})
	dash, err := QueryDashboard(todayStr, "web", "all", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if dash.Global.PV != 3 || dash.Scoped.PV != 2 || len(dash.Sources) != 1 || dash.Sources[0].Id != "src_a" || dash.Sources[0].Count != 1 {
		t.Fatalf("unexpected today web dashboard: global=%+v scoped=%+v sources=%+v", dash.Global, dash.Scoped, dash.Sources)
	}
	tvboxSources, err := QuerySourceCalls(todayStr, "tvbox", "all")
	if err != nil || len(tvboxSources) != 0 {
		t.Fatalf("expected empty tvbox sources before tvbox events, got %+v err=%v", tvboxSources, err)
	}
	allSources, err := QuerySourceCalls(todayStr, "all", "all")
	if err != nil || len(allSources) != 2 {
		t.Fatalf("expected 2 total sources across all modules, got %+v err=%v", allSources, err)
	}
	if len(dash.PlayTops) != 1 || dash.PlayTops[0].Key != "301" {
		t.Fatalf("expected playTops only contain VOD 301, got %+v", dash.PlayTops)
	}
	if len(dash.LiveTops) != 1 || dash.LiveTops[0].Key != "CCTV1" || dash.LiveTops[0].Category != "央视频道" {
		t.Fatalf("expected liveTops contain enriched CCTV1, got %+v", dash.LiveTops)
	}

	// 2. 写入历史日归档数据，验证分端 Action 隔离与片源分布持久化查询
	yesterday := store.StartOfLocalDay(now).AddDate(0, 0, -1)
	yStr := yesterday.Format("2006-01-02")
	err = rollup.PersistDaily(model.AccessDailyStats{
		Day:                     yStr,
		PV:                      10,
		UV:                      5,
		WebPV:                   6,
		WebUV:                   3,
		AppPV:                   4,
		AppUV:                   2,
		ActionJSON:              `{"play":5,"search":5}`,
		WebActionJSON:           `{"play":5,"browse":1}`,
		AppActionJSON:           `{"search":4}`,
		SourceCallsJSON:         `{"src_a":7}`,
		WebSourceCallsJSON:      `{"src_a":5}`,
		AppSourceCallsJSON:      `{"src_b":2}`,
		PlatformSourceCallsJSON: `{"android":{"src_b":2}}`,
		TvboxSourceCallsJSON:    `{"src_a":9}`,
		PlatformModelsJSON:      `{"android":{"Pixel 9":3}}`,
		VersionJSON:             `{"android":{"1.0.0":4}}`,
		RolledAt:                now,
	}, []model.AccessDailyTop{
		{Day: yStr, Kind: "web_play", Rank: 1, ItemKey: "301", Count: 5, Title: "星际穿越"},
	})
	if err != nil {
		t.Fatal(err)
	}

	webHist, err := QueryOverviewScope(yStr, "web", "all")
	if err != nil {
		t.Fatal(err)
	}
	if webHist.Action["play"] != 5 || webHist.Action["search"] != 0 {
		t.Fatalf("expected isolated web actions on historical day, got %+v", webHist.Action)
	}

	srcHist, err := QuerySourceCalls(yStr, "all", "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(srcHist) != 1 || srcHist[0].Count != 7 {
		t.Fatalf("expected persisted source calls=7 on historical day, got %+v", srcHist)
	}
	webSrcHist, err := QuerySourceCalls(yStr, "web", "all")
	if err != nil || len(webSrcHist) != 1 || webSrcHist[0].Id != "src_a" || webSrcHist[0].Count != 5 {
		t.Fatalf("expected persisted web source calls src_a=5, got %+v err=%v", webSrcHist, err)
	}
	andSrcHist, err := QuerySourceCalls(yStr, "app", "android")
	if err != nil || len(andSrcHist) != 1 || andSrcHist[0].Id != "src_b" || andSrcHist[0].Count != 2 {
		t.Fatalf("expected persisted android source calls src_b=2, got %+v err=%v", andSrcHist, err)
	}
	iosSrcHist, err := QuerySourceCalls(yStr, "app", "ios")
	if err != nil || len(iosSrcHist) != 0 {
		t.Fatalf("expected empty ios source calls on historical day, got %+v err=%v", iosSrcHist, err)
	}
	tvboxSrcHist, err := QuerySourceCalls(yStr, "tvbox", "all")
	if err != nil || len(tvboxSrcHist) != 0 {
		t.Fatalf("expected empty tvbox source calls on historical day, got %+v err=%v", tvboxSrcHist, err)
	}
	andHistOv, err := QueryOverviewScope(yStr, "app", "android")
	if err != nil || andHistOv.Models["Pixel 9"] != 3 {
		t.Fatalf("expected android isolated models on historical day, got %+v err=%v", andHistOv, err)
	}
	iosHistOv, err := QueryOverviewScope(yStr, "app", "ios")
	if err != nil || len(iosHistOv.Models) != 0 {
		t.Fatalf("expected empty ios isolated models on historical day, got %+v err=%v", iosHistOv, err)
	}

	// 3. 验证历史日完整看板查询（含 AccessDailyTop 的 rank 排序）及 ORDER BY 引号转义
	histDash, err := QueryDashboard(yStr, "web", "all", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if histDash.Day != yStr || len(histDash.PlayTops) != 1 || histDash.PlayTops[0].Key != "301" {
		t.Fatalf("unexpected historical dashboard: %+v", histDash)
	}
	sqlStr := gdb.ToSQL(func(tx *gorm.DB) *gorm.DB {
		var rows []model.AccessDailyTop
		return tx.Where("day = ? AND kind = ?", yStr, "web_play").
			Order(clause.OrderByColumn{Column: clause.Column{Name: "rank"}}).
			Limit(50).Find(&rows)
	})
	if !strings.Contains(sqlStr, "`rank`") && !strings.Contains(sqlStr, `"rank"`) {
		t.Fatalf("expected quoted rank column in ORDER BY SQL, got %q", sqlStr)
	}

	// 4. 验证 App 分平台流水与机型隔离、以及未归档昨日在 AvailableDays 中可见
	store.WriteBatch([]*types.Event{
		{Ts: now, Method: "PAGE", Path: "/play", Page: "/play", Action: types.ActionPlay, ClientType: "ios", DeviceModel: "iPhone 16", Resource: "301", PlayMember: "301", UVMember: "ios1"},
		{Ts: now, Method: "PAGE", Path: "/search", Page: "/search", Action: types.ActionSearch, ClientType: "android", Resource: "科幻", UVMember: "and1"},
	})
	iosOv, err := QueryOverviewScope(todayStr, "app", "ios")
	if err != nil || iosOv.Models["iPhone 16"] != 1 || iosOv.Models["Pixel 9"] != 0 {
		t.Fatalf("expected isolated ios models, got %+v err=%v", iosOv, err)
	}
	iosLogs, err := QueryLogsPage(LogsQuery{Day: todayStr, Module: "app", Platform: "ios", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if iosLogs.Total != 1 || len(iosLogs.List) != 1 || iosLogs.List[0].ClientType != "ios" {
		t.Fatalf("expected isolated ios logs, got %+v", iosLogs)
	}

	// 删除昨日 DB 行后写入 Redis 昨日聚合，验证 ListAvailableDays 能探测未归档昨日
	gdb.Where("day = ?", yStr).Delete(&model.AccessDailyStats{})
	store.WriteBatch([]*types.Event{
		{Ts: yesterday.Add(9 * time.Hour), Method: "PAGE", Path: "/", Page: "/", Action: types.ActionBrowse, ClientType: "web", UVMember: "u_y"},
	})
	days := ListAvailableDays(now)
	if len(days) < 2 || days[1] != yStr {
		t.Fatalf("expected unarchived yesterday %s in availableDays, got %v", yStr, days)
	}

	// 5. 历史日查询流水在 Redis 不可用时应优雅返回空，不报错
	db.Rdb = nil
	histLogs, err := QueryLogsPage(LogsQuery{Day: yStr, Module: "all", Page: 1, PageSize: 10})
	if err != nil || histLogs.Total != 0 {
		t.Fatalf("expected empty logs without error for historical day when redis nil, got %+v err=%v", histLogs, err)
	}
}
