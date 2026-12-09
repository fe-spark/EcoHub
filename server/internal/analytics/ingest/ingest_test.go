package ingest

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"server/internal/analytics/config"
	"server/internal/analytics/types"
	appcfg "server/internal/config"

	"github.com/gin-gonic/gin"
)

func TestBuildPageEvent_SecurityAndRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ResetPageHitsForTest()
	t.Cleanup(ResetPageHitsForTest)
	appcfg.AnalyticsIPSalt = []byte("test-salt")

	// 1. 拒绝 javascript: / // 外链路径
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	c.Request.RemoteAddr = "127.0.0.1:12345"
	if evt := BuildPageEvent(c, types.TrackViewPayload{Action: "browse", Path: "javascript:alert(1)"}); evt != nil {
		t.Fatalf("expected javascript: path rejected, got %+v", evt)
	}
	if evt := BuildPageEvent(c, types.TrackViewPayload{Action: "browse", Path: "//evil.com"}); evt != nil {
		t.Fatalf("expected protocol-relative path rejected, got %+v", evt)
	}

	// 2. 合法请求通过
	evt := BuildPageEvent(c, types.TrackViewPayload{
		Action:        "play",
		Resource:      "123",
		ResourceTitle: "测试电影",
		Path:          "/play?id=123",
		Source:        "web",
	})
	if evt == nil || evt.PlayMember != "123" || evt.ClientType != "web" {
		t.Fatalf("unexpected page event: %+v", evt)
	}

	// 3. 单 IP 窗口防刷限流
	ip := "203.0.113.55"
	for i := 0; i < maxPageEventsPerIPWindow; i++ {
		if PageTooFast(ip, "/film/"+string(rune('a'+i%26))+string(rune('0'+i))) {
			t.Fatalf("request %d should not be throttled", i)
		}
	}
	if !PageTooFast(ip, "/film/overflow") {
		t.Fatal("expected IP window rate limit after overflow")
	}
}

func TestFromContext_ProvideAndCollectorLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	appcfg.AnalyticsIPSalt = []byte("test-salt")
	prev := config.IsEnabled()
	config.SetEnabled(true)
	t.Cleanup(func() { config.SetEnabled(prev) })

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&ids=88&key=secret123", nil)
	c.Request.RemoteAddr = "10.0.0.2:9000"

	evt := FromContext(c, 35*time.Millisecond)
	if evt == nil || evt.Action != types.ActionPlay || evt.PlayMember != "88" {
		t.Fatalf("unexpected provide event: %+v", evt)
	}
	if evt.Query == "" || evt.Query == "key=secret123" {
		t.Fatalf("expected key stripped from query: %q", evt.Query)
	}

	StartCollector()
	Collect(evt)
	Shutdown(time.Second)

	prevLookup := lookupActiveSourceID
	lookupActiveSourceID = func() string { return "src_primary" }
	t.Cleanup(func() { lookupActiveSourceID = prevLookup })

	cCfg, _ := gin.CreateTestContext(httptest.NewRecorder())
	cCfg.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?ac=config", nil)
	cCfg.Request.RemoteAddr = "10.0.0.2:9000"
	if cfgEvt := FromContext(cCfg, 5*time.Millisecond); cfgEvt == nil || cfgEvt.CollectSourceId != "" {
		t.Fatalf("expected non-play provide request not attributed to collect source, got %+v", cfgEvt)
	}

	cPlay, _ := gin.CreateTestContext(httptest.NewRecorder())
	cPlay.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?ids=99", nil)
	cPlay.Request.RemoteAddr = "10.0.0.2:9000"
	if playEvt := FromContext(cPlay, 5*time.Millisecond); playEvt == nil || playEvt.PlayMember != "99" || playEvt.CollectSourceId != "src_primary" {
		t.Fatalf("expected ids=99 provide request attributed to play and collect source, got %+v", playEvt)
	}

	cLive, _ := gin.CreateTestContext(httptest.NewRecorder())
	cLive.Request = httptest.NewRequest(http.MethodGet, "/api/provide/live?channel=CCTV1", nil)
	cLive.Request.RemoteAddr = "10.0.0.2:9000"
	if liveEvt := FromContext(cLive, 5*time.Millisecond); liveEvt == nil || liveEvt.Action != types.ActionLive || liveEvt.Resource != "CCTV1" {
		t.Fatalf("expected /api/provide/live mapped to ActionLive, got %+v", liveEvt)
	}

	cTvboxCfg, _ := gin.CreateTestContext(httptest.NewRecorder())
	cTvboxCfg.Request = httptest.NewRequest(http.MethodGet, "/api/provide/tvbox", nil)
	cTvboxCfg.Request.RemoteAddr = "10.0.0.2:9000"
	if tvEvt := FromContext(cTvboxCfg, 5*time.Millisecond); tvEvt == nil || tvEvt.Action != types.ActionConfig || tvEvt.Resource != "config" || tvEvt.CollectSourceId != "" {
		t.Fatalf("expected /api/provide/tvbox mapped to ActionConfig, got %+v", tvEvt)
	}

	cAppCfg, _ := gin.CreateTestContext(httptest.NewRecorder())
	cAppCfg.Request = httptest.NewRequest(http.MethodGet, "/api/provide/app", nil)
	cAppCfg.Request.RemoteAddr = "10.0.0.2:9000"
	if appEvt := FromContext(cAppCfg, 5*time.Millisecond); appEvt == nil || appEvt.Action != types.ActionConfig || appEvt.Resource != "config" || appEvt.CollectSourceId != "" {
		t.Fatalf("expected /api/provide/app mapped to ActionConfig, got %+v", appEvt)
	}

	cListDetail, _ := gin.CreateTestContext(httptest.NewRecorder())
	cListDetail.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&pg=1", nil)
	cListDetail.Request.RemoteAddr = "10.0.0.2:9000"
	if listEvt := FromContext(cListDetail, 5*time.Millisecond); listEvt == nil || listEvt.Action != types.ActionProvide || listEvt.CollectSourceId != "" || listEvt.PlayMember != "" {
		t.Fatalf("expected /api/provide/vod?ac=detail&pg=1 mapped to ActionProvide without collect source, got %+v", listEvt)
	}

	cBatchDetail, _ := gin.CreateTestContext(httptest.NewRecorder())
	cBatchDetail.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&ids=201,202", nil)
	cBatchDetail.Request.RemoteAddr = "10.0.0.2:9000"
	if batchEvt := FromContext(cBatchDetail, 5*time.Millisecond); batchEvt == nil || batchEvt.Action != types.ActionProvide || batchEvt.CollectSourceId != "" || batchEvt.PlayMember != "" {
		t.Fatalf("expected batch ids detail mapped to ActionProvide without collect source, got %+v", batchEvt)
	}
}

func TestBuildPageEvent_ActionLiveDoesNotPollutePlayMember(t *testing.T) {
	gin.SetMode(gin.TestMode)
	appcfg.AnalyticsIPSalt = []byte("test-salt")
	ResetPageHitsForTest()
	t.Cleanup(ResetPageHitsForTest)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	c.Request.RemoteAddr = "203.0.113.10:9001"

	evt := BuildPageEvent(c, types.TrackViewPayload{
		Action:         types.ActionLive,
		Resource:       "CCTV1",
		ResourceTitle:  "CCTV1",
		ResourcePoster: "https://example.com/cctv1.png",
		ResourceCat:    "央视频道",
		Source:         "web",
		Path:           "/live",
		Page:           "/live",
	})
	if evt == nil {
		t.Fatal("expected ActionLive page event to be accepted")
	}
	if evt.Action != types.ActionLive {
		t.Fatalf("expected action=live, got %q", evt.Action)
	}
	if evt.PlayMember != "" {
		t.Fatalf("expected empty PlayMember for live event, got %q", evt.PlayMember)
	}
	if evt.ResourceTitle != "CCTV1" || evt.ResourceCat != "央视频道" {
		t.Fatalf("unexpected live event metadata: %+v", evt)
	}

	// 同公网 IP 2 秒内切换到不同频道不应被 /live 路由限流吞掉
	evt2 := BuildPageEvent(c, types.TrackViewPayload{
		Action:        types.ActionLive,
		Resource:      "CCTV2",
		ResourceTitle: "CCTV2",
		Source:        "web",
		Path:          "/live",
		Page:          "/live",
	})
	if evt2 == nil || evt2.Resource != "CCTV2" {
		t.Fatalf("expected rapid live channel switch to be recorded, got %+v", evt2)
	}

	// 同公网 IP 2 秒内重复上报同一频道应触发防抖丢弃
	if dup := BuildPageEvent(c, types.TrackViewPayload{
		Action:        types.ActionLive,
		Resource:      "CCTV1",
		ResourceTitle: "CCTV1",
		Source:        "web",
		Path:          "/live",
		Page:          "/live",
	}); dup != nil {
		t.Fatalf("expected duplicate live report within 2s to be debounced, got %+v", dup)
	}
}

func TestBuildPageEvent_NormalizesPlayGroupCollectSource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	appcfg.AnalyticsIPSalt = []byte("test-salt")
	ResetPageHitsForTest()
	t.Cleanup(ResetPageHitsForTest)

	prevExists := lookupSourceExists
	prevActive := lookupActiveSourceID
	lookupSourceExists = func(id string) bool {
		return id == "subo" || id == "feifan"
	}
	lookupActiveSourceID = func() string { return "subo" }
	t.Cleanup(func() {
		lookupSourceExists = prevExists
		lookupActiveSourceID = prevActive
	})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	c.Request.RemoteAddr = "203.0.113.20:9002"

	// 1. 直接传递纯净副站 ID
	evtDirect := BuildPageEvent(c, types.TrackViewPayload{
		Action:        types.ActionPlay,
		Resource:      "1001",
		CollectSource: "feifan",
		Source:        "web",
		Path:          "/play?id=1001",
	})
	if evtDirect == nil || evtDirect.CollectSourceId != "feifan" {
		t.Fatalf("expected direct peer source feifan, got %+v", evtDirect)
	}

	// 2. 传递带 #0 组下标的 PlayLinkVo.Id（如旧版 App 或透传 id）应剥离后缀归入对应采集站
	evtGroup := BuildPageEvent(c, types.TrackViewPayload{
		Action:        types.ActionPlay,
		Resource:      "1002",
		CollectSource: "feifan#0",
		Source:        "android",
		Path:          "PlayPage",
	})
	if evtGroup == nil || evtGroup.CollectSourceId != "feifan" {
		t.Fatalf("expected grouped peer source feifan#0 normalized to feifan, got %+v", evtGroup)
	}

	// 3. 未知站点或手动线路不应伪造归入主站或脏 ID
	evtUnknown := BuildPageEvent(c, types.TrackViewPayload{
		Action:        types.ActionPlay,
		Resource:      "1003",
		CollectSource: "manual#0",
		Source:        "web",
		Path:          "/play?id=1003",
	})
	if evtUnknown == nil || evtUnknown.CollectSourceId != "" {
		t.Fatalf("expected unknown/manual source to yield empty CollectSourceId, got %+v", evtUnknown)
	}
}
