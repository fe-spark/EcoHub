package banner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"server/internal/model"
	"server/internal/tmdb"

	"github.com/gin-gonic/gin"
)

func TestBannerProgress_WatchAndStream(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	_ = gdb.Create(&model.PrimaryState{Id: 1, PrimarySourceId: "src1"}).Error
	clearBannerProgress("src1")
	t.Cleanup(func() { clearBannerProgress("src1") })

	ch := make(chan BannerTaskProgress, 8)
	unsub := WatchBannerProgress("src1", func(p BannerTaskProgress) {
		ch <- p
	})

	publishBannerProgress(BannerTaskProgress{SourceId: "src1", Phase: "arranging"})
	publishBannerProgress(BannerTaskProgress{SourceId: "src1", Phase: "scraping", Total: 3, Current: 1, Scraped: 1})
	publishBannerProgress(BannerTaskProgress{SourceId: "src1", Phase: "done", Total: 3, Current: 3, Scraped: 2, Linked: 1})

	var phases []string
	for i := 0; i < 3; i++ {
		select {
		case p := <-ch:
			phases = append(phases, p.Phase)
		case <-time.After(time.Second):
			t.Fatalf("timeout waiting progress event %d", i)
		}
	}
	unsub()
	if strings.Join(phases, ",") != "arranging,scraping,done" {
		t.Fatalf("unexpected phase sequence: %v", phases)
	}
	snap := GetBannerProgress("src1")
	if snap.Phase != "done" || snap.Scraped != 2 || snap.Linked != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// 验证 SSE 端点能推送快照并在取消时退出。
	gin.SetMode(gin.TestMode)
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/manage/banners/progress-stream?sourceId=src1", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = req

	done := make(chan struct{})
	go func() {
		defer close(done)
		(&BannerHandler{}).BannerProgressStream(c)
	}()
	time.Sleep(50 * time.Millisecond)
	publishBannerProgress(BannerTaskProgress{SourceId: "src1", Phase: "scraping", Total: 2, Current: 2, Scraped: 2})
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("SSE handler did not exit on context cancel")
	}

	body := w.Body.String()
	if !strings.Contains(body, "event: progress") || !strings.Contains(body, `"phase":"done"`) || !strings.Contains(body, `"phase":"scraping"`) {
		t.Fatalf("unexpected SSE output: %s", body)
	}

	// 验证不存在的 sourceId 返回 404，防止前端 200 空响应重连风暴。
	req404 := httptest.NewRequest(http.MethodGet, "/api/manage/banners/progress-stream?sourceId=not-exists", nil)
	w404 := httptest.NewRecorder()
	c404, _ := gin.CreateTestContext(w404)
	c404.Request = req404
	(&BannerHandler{}).BannerProgressStream(c404)
	if w404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown sourceId, got %d body=%s", w404.Code, w404.Body.String())
	}

	// 验证后台刮削异常提前退出时（如全局 TMDB 未启用）不会把进度卡在 scraping。
	publishBannerProgress(BannerTaskProgress{SourceId: "src1", Phase: "scraping", Total: 2, Current: 0})
	enrichBannerSlotsTMDB(context.Background(), "src1", []int64{101, 102})
	if afterExit := GetBannerProgress("src1"); afterExit.Phase != "idle" {
		t.Fatalf("expected progress cleared on early exit, got %+v", afterExit)
	}

	// 验证批量重排跳过非法配置站点时，不会把该站点进度卡死在 arranging。
	if err := gdb.Create(&model.BannerQuickConfig{
		SourceId:      "src2",
		Strategy:      "invalid_strategy",
		QuotasJSON:    `[{"categoryId":1,"count":1}]`,
		AutoSync:      true,
		ConfigVersion: 1,
		UpdatedAt:     time.Now(),
	}).Error; err != nil {
		t.Fatalf("seed invalid config: %v", err)
	}
	BannerSvc.SyncAllAutoBanners()
	if src2Prog := GetBannerProgress("src2"); src2Prog.Phase != "idle" {
		t.Fatalf("expected invalid site progress cleared after batch sync, got %+v", src2Prog)
	}

	// 验证异步保存轮播设置立即返回，后台完成重排并把进度置为 done。
	_ = gdb.Create(&model.SourceCategory{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1}).Error
	seedBannerFilm(t, gdb, 8801, "src1", 22, "异步重排电影", 100)
	hot := "hot"
	off := false
	asyncCfg, err := BannerSvc.SaveQuickSettingsAsync(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:   &hot,
		Quotas:     []BannerQuota{{CategoryID: 22, Count: 1}},
		ManualMode: &off,
	})
	if err != nil || asyncCfg.Rearranged {
		t.Fatalf("expected async save return immediately without blocking sync, got %+v err=%v", asyncCfg, err)
	}
	if !waitSourceBannerSyncIdleForTest(3 * time.Second) {
		t.Fatal("async source banner sync worker timeout")
	}
	if listView, err := BannerSvc.List("src1"); err != nil || len(listView.Items) != 1 || listView.Items[0].Mid != 8801 {
		t.Fatalf("expected async sync populate 8801, got %+v err=%v", listView.Items, err)
	}

	// 验证 POST /manage/banners/sync 带 async=true 时立即返回 accepted 且后台完成重排。
	if err := BannerSvc.SyncSourceBannerAsync(context.Background(), "src1"); err != nil {
		t.Fatalf("SyncSourceBannerAsync failed: %v", err)
	}
	if !waitSourceBannerSyncIdleForTest(3 * time.Second) {
		t.Fatal("async BannerSync worker timeout")
	}

	// 验证仅保存轮播设置（不触发重排）时保留已有轮播片位且返回 Rearranged=false。
	manualOn := true
	onlyCfg, err := BannerSvc.SaveQuickSettingsOnly(context.Background(), "src1", BannerQuickSettingsInput{
		ManualMode: &manualOn,
	})
	if err != nil || !onlyCfg.ManualMode || onlyCfg.Rearranged {
		t.Fatalf("expected SaveQuickSettingsOnly keep Rearranged=false and enable manualMode, got %+v err=%v", onlyCfg, err)
	}
	if listView, err := BannerSvc.List("src1"); err != nil || len(listView.Items) != 1 || listView.Items[0].Mid != 8801 {
		t.Fatalf("expected SaveQuickSettingsOnly preserve existing slot 8801, got %+v err=%v", listView.Items, err)
	}
}

func TestBannerSyncWorker_SettlesErrorWhenPrecheckFails(t *testing.T) {
	setupBannerSvcDB(t)
	clearBannerProgress("src-missing")
	clearBannerProgress("src1")
	t.Cleanup(func() {
		clearBannerProgress("src-missing")
		clearBannerProgress("src1")
	})

	// 1. 站点不存在导致前置校验失败时，不应永久卡在 arranging，应转为 error。
	publishBannerProgress(BannerTaskProgress{SourceId: "src-missing", Phase: "arranging"})
	sourceSyncMu.Lock()
	sourceSyncRunning["src-missing"] = true
	sourceSyncMu.Unlock()
	runSourceBannerSyncWorker("src-missing")
	if snap := GetBannerProgress("src-missing"); snap.Phase != "error" || snap.Message == "" {
		t.Fatalf("expected arranging settled to error on precheck failure, got %+v", snap)
	}

	// 2. 若在执行前站点已切为手动排片，工作协程跳过时应清理为 idle。
	hot := "hot"
	on := true
	if _, err := BannerSvc.SaveQuickSettingsOnly(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:   &hot,
		Quotas:     []BannerQuota{{CategoryID: 22, Count: 1}},
		ManualMode: &on,
	}); err != nil {
		t.Fatalf("seed manual config: %v", err)
	}
	publishBannerProgress(BannerTaskProgress{SourceId: "src1", Phase: "arranging"})
	sourceSyncMu.Lock()
	sourceSyncRunning["src1"] = true
	sourceSyncMu.Unlock()
	runSourceBannerSyncWorker("src1")
	if snap := GetBannerProgress("src1"); snap.Phase != "idle" {
		t.Fatalf("expected arranging cleared to idle in manual mode, got %+v", snap)
	}
}

func TestBannerSync_BatchAndSingleSourceSerialized(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	clearBannerProgress("src1")
	t.Cleanup(func() { clearBannerProgress("src1") })

	_ = gdb.Create(&model.PrimaryState{Id: 1, PrimarySourceId: "src1"}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1}).Error
	seedBannerFilm(t, gdb, 9901, "src1", 22, "串行排片电影", 100)

	hot := "hot"
	on := true
	off := false
	if _, err := BannerSvc.SaveQuickSettingsOnly(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:   &hot,
		Quotas:     []BannerQuota{{CategoryID: 22, Count: 1}},
		ManualMode: &off,
		AutoSync:   &on,
	}); err != nil {
		t.Fatalf("save quick config: %v", err)
	}

	// 持有单站执行锁期间，批量重排与单站异步重排均必须阻塞等待，不能并发交错执行。
	unlock := lockSourceBannerExec("src1")
	batchDone := make(chan struct{})
	go func() {
		defer close(batchDone)
		BannerSvc.SyncAllAutoBanners()
	}()
	if err := BannerSvc.SyncSourceBannerAsync(context.Background(), "src1"); err != nil {
		unlock()
		t.Fatalf("SyncSourceBannerAsync failed: %v", err)
	}

	select {
	case <-batchDone:
		unlock()
		t.Fatal("batch sync did not wait for per-source execution lock")
	case <-time.After(80 * time.Millisecond):
	}
	unlock()

	select {
	case <-batchDone:
	case <-time.After(3 * time.Second):
		t.Fatal("batch sync timeout after unlock")
	}
	if !waitSourceBannerSyncIdleForTest(3 * time.Second) {
		t.Fatal("single source async sync worker timeout")
	}
	if snap := GetBannerProgress("src1"); snap.Phase != "done" {
		t.Fatalf("expected progress settled at done, got %+v", snap)
	}
	if listView, err := BannerSvc.List("src1"); err != nil || len(listView.Items) != 1 || listView.Items[0].Mid != 9901 {
		t.Fatalf("expected src1 populated with 9901, got %+v err=%v", listView.Items, err)
	}
}

func TestBannerTMDBWorker_StopsWhenManualModeOrAutoScrapeDisabled(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	if err := gdb.AutoMigrate(&model.TMDBConfigRecord{}, &model.ProxyConfigRecord{}, &model.SearchTagItem{}); err != nil {
		t.Fatalf("migrate extra tmdb tables: %v", err)
	}
	clearBannerTMDBStateForTest()
	clearBannerProgress("src1")
	t.Cleanup(func() {
		clearBannerTMDBStateForTest()
		clearBannerProgress("src1")
	})

	_ = gdb.Create(&model.PrimaryState{Id: 1, PrimarySourceId: "src1"}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src1", SourceTypeId: 22, RawName: "电影", Sort: 1}).Error
	seedBannerFilm(t, gdb, 9910, "src1", 22, "待隔离影片", 100)
	_ = gdb.Create(&model.BannerSlot{
		Id:        "slot-9910",
		SourceId:  "src1",
		Mid:       9910,
		Sort:      1,
		ImageMode: model.BannerImageFollow,
	}).Error

	var searchCalls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		searchCalls.Add(1)
		w.WriteHeader(http.StatusNotFound)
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

	hot := "hot"
	on := true
	off := false
	if _, err := BannerSvc.SaveQuickSettingsOnly(context.Background(), "src1", BannerQuickSettingsInput{
		Strategy:   &hot,
		Quotas:     []BannerQuota{{CategoryID: 22, Count: 1}},
		ManualMode: &off,
		AutoScrape: &on,
	}); err != nil {
		t.Fatalf("save quick config: %v", err)
	}

	// 1. 若任务入队后关闭自动刮削，saveQuickSettings 应移除队列且不残留 scraping 状态。
	bannerTMDBMu.Lock()
	enqueueBannerTMDBJobLocked("src1", []int64{9910})
	bannerTMDBMu.Unlock()
	if _, err := BannerSvc.SaveQuickSettingsOnly(context.Background(), "src1", BannerQuickSettingsInput{
		AutoScrape: &off,
	}); err != nil {
		t.Fatalf("disable autoScrape: %v", err)
	}
	if hasQueuedBannerTMDBJob("src1") {
		t.Fatal("expected queued TMDB job removed when autoScrape disabled")
	}

	// 2. 若已在执行阶段且站点切换为手动模式，enrichBannerSlotsTMDB 应中止刮削并清理进度。
	if _, err := BannerSvc.SaveQuickSettingsOnly(context.Background(), "src1", BannerQuickSettingsInput{
		ManualMode: &on,
		AutoScrape: &on,
	}); err != nil {
		t.Fatalf("enable manualMode: %v", err)
	}
	publishBannerProgress(BannerTaskProgress{SourceId: "src1", Phase: "scraping", Total: 1, Current: 0})
	enrichBannerSlotsTMDB(context.Background(), "src1", []int64{9910})
	if searchCalls.Load() != 0 {
		t.Fatalf("expected no TMDB HTTP calls in manualMode, got %d", searchCalls.Load())
	}
	if snap := GetBannerProgress("src1"); snap.Phase != "idle" {
		t.Fatalf("expected scraping progress cleared in manualMode, got %+v", snap)
	}
}
