package ingest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"server/internal/analytics/config"
	"server/internal/analytics/telemetry"
	"server/internal/analytics/types"
	appcfg "server/internal/config"
	"server/internal/model"
	"server/internal/utils"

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
	if evt := BuildPageEvent(c, types.TrackViewPayload{Action: "browse", Source: "android", Path: "javascript:alert(1)"}); evt != nil {
		t.Fatalf("expected non-web javascript: path rejected, got %+v", evt)
	}

	// 2. 合法请求通过并裁剪动态/敏感 query（超长外链在前、业务 id 在后时仍能保留 id）
	longExt := "https%3A%2F%2Fevil.example%2F" + "abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789abcdefghij0123456789"
	evt := BuildPageEvent(c, types.TrackViewPayload{
		Action:        "play",
		Resource:      "123",
		ResourceTitle: "测试电影",
		Path:          "/play?u=" + longExt + "&currentTime=502&token=secret&id=123#comment",
		Source:        "web",
		Screen:        "390x844",
	})
	if evt == nil || evt.PlayMember != "123" || evt.ClientType != "web" || evt.Screen != "390x844" || evt.ClientIP != "127.0.0.1" {
		t.Fatalf("unexpected page event: %+v", evt)
	}
	if evt.Path != "/play?id=123" {
		t.Fatalf("expected sanitized play path /play?id=123, got %q", evt.Path)
	}

	// 2.1 App 路径归一化与 OS 推断
	cApp, _ := gin.CreateTestContext(httptest.NewRecorder())
	cApp.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	cApp.Request.Header.Set("User-Agent", "EcoHub-App/1.3.0")
	cApp.Request.RemoteAddr = "203.0.113.88:12345"
	appEvt := BuildPageEvent(cApp, types.TrackViewPayload{Action: "browse", Path: "IndexPage"})
	if appEvt == nil || appEvt.ClientType != "android" || appEvt.OS != "Android" || appEvt.Path != "/" {
		t.Fatalf("unexpected android normalized event: %+v", appEvt)
	}
	cOhos, _ := gin.CreateTestContext(httptest.NewRecorder())
	cOhos.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	cOhos.Request.Header.Set("User-Agent", "EcoHub-OHOS/1.5.3")
	cOhos.Request.RemoteAddr = "203.0.113.89:12345"
	ohosEvt := BuildPageEvent(cOhos, types.TrackViewPayload{Action: "play", Resource: "777", Path: "PlayPage", Source: "harmony"})
	if ohosEvt == nil || ohosEvt.ClientType != "harmony" || ohosEvt.OS != "HarmonyOS" || ohosEvt.Path != "/play" {
		t.Fatalf("unexpected harmony normalized event: %+v", ohosEvt)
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
	mockUmami := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(mockUmami.Close)

	prev := config.CurrentConfig()
	config.SyncRuntime(model.AnalyticsConfig{
		Umami: model.UmamiConfig{Enabled: true, Host: mockUmami.URL, WebsiteId: "site-uuid-test"},
	})
	t.Cleanup(func() { config.SyncRuntime(prev) })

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
	if playEvt := FromContext(cPlay, 5*time.Millisecond); playEvt == nil || playEvt.Action != types.ActionPlay || playEvt.PlayMember != "99" || playEvt.CollectSourceId != "" {
		t.Fatalf("expected ids=99 provide request attributed to play without fake primary collect source, got %+v", playEvt)
	}
	cPlayDup, _ := gin.CreateTestContext(httptest.NewRecorder())
	cPlayDup.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&ids=99", nil)
	cPlayDup.Request.RemoteAddr = "10.0.0.2:9000"
	if playDup := FromContext(cPlayDup, 5*time.Millisecond); playDup == nil || playDup.Action != types.ActionProvide {
		t.Fatalf("expected duplicate tvbox play within 30s downgraded to ActionProvide, got %+v", playDup)
	}

	ResetProvideSearchHitsForTest()
	t.Cleanup(ResetProvideSearchHitsForTest)
	cSearch1, _ := gin.CreateTestContext(httptest.NewRecorder())
	cSearch1.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?wd=%E5%87%A1%E4%BA%BA", nil)
	cSearch1.Request.RemoteAddr = "10.0.0.2:9000"
	if s1 := FromContext(cSearch1, 5*time.Millisecond); s1 == nil || s1.Action != types.ActionSearch || s1.Resource != "凡人" {
		t.Fatalf("expected first tvbox search recorded as ActionSearch, got %+v", s1)
	}
	cSearchDup, _ := gin.CreateTestContext(httptest.NewRecorder())
	cSearchDup.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&wd=%E5%87%A1%E4%BA%BA", nil)
	cSearchDup.Request.RemoteAddr = "10.0.0.2:9000"
	if sDup := FromContext(cSearchDup, 5*time.Millisecond); sDup == nil || sDup.Action != types.ActionProvide {
		t.Fatalf("expected duplicate tvbox search within window downgraded to ActionProvide, got %+v", sDup)
	}
	cSearchPg2, _ := gin.CreateTestContext(httptest.NewRecorder())
	cSearchPg2.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?wd=%E5%BA%86%E4%BD%99%E5%B9%B4&pg=2", nil)
	cSearchPg2.Request.RemoteAddr = "10.0.0.2:9000"
	if sPg2 := FromContext(cSearchPg2, 5*time.Millisecond); sPg2 == nil || sPg2.Action != types.ActionProvide {
		t.Fatalf("expected paginated tvbox search pg=2 downgraded to ActionProvide, got %+v", sPg2)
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

	// 4. App 播放页 2 秒内切换不同采集站线路不应被防抖吞掉，同线路重复上报仍应防抖
	evtAppPrimary := BuildPageEvent(c, types.TrackViewPayload{
		Action:        types.ActionPlay,
		Resource:      "1004",
		CollectSource: "subo",
		Source:        "android",
		Page:          "PlayPage",
		Path:          "PlayPage",
	})
	if evtAppPrimary == nil || evtAppPrimary.CollectSourceId != "subo" {
		t.Fatalf("expected initial android play subo accepted, got %+v", evtAppPrimary)
	}
	evtAppSwitch := BuildPageEvent(c, types.TrackViewPayload{
		Action:        types.ActionPlay,
		Resource:      "1004",
		CollectSource: "feifan",
		Source:        "android",
		Page:          "PlayPage",
		Path:          "PlayPage",
	})
	if evtAppSwitch == nil || evtAppSwitch.CollectSourceId != "feifan" {
		t.Fatalf("expected rapid source switch to feifan not throttled, got %+v", evtAppSwitch)
	}
	if evtAppDup := BuildPageEvent(c, types.TrackViewPayload{
		Action:        types.ActionPlay,
		Resource:      "1004",
		CollectSource: "feifan",
		Source:        "android",
		Page:          "PlayPage",
		Path:          "PlayPage",
	}); evtAppDup != nil {
		t.Fatalf("expected duplicate feifan play within 2s throttled, got %+v", evtAppDup)
	}
}

func TestResolveRequestHost_ForwardedHost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ResetPageHitsForTest()
	t.Cleanup(ResetPageHitsForTest)
	appcfg.AnalyticsIPSalt = []byte("test-salt")

	// 1. 可信本地代理（Next.js rewrite）将 Host 改写为 127.0.0.1:8080，应读取 X-Forwarded-Host
	cPage, _ := gin.CreateTestContext(httptest.NewRecorder())
	cPage.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	cPage.Request.Host = "127.0.0.1:8080"
	cPage.Request.RemoteAddr = "127.0.0.1:54321"
	cPage.Request.Header.Set("X-Forwarded-Host", "148.135.106.141:3000")
	pageEvt := BuildPageEvent(cPage, types.TrackViewPayload{Action: types.ActionBrowse, Path: "/"})
	if pageEvt == nil || pageEvt.Host != "148.135.106.141:3000" {
		t.Fatalf("expected page event host 148.135.106.141:3000, got %+v", pageEvt)
	}

	// 2. 多级代理取 X-Forwarded-Host 首段（同时覆盖 FromContext）
	cProvide, _ := gin.CreateTestContext(httptest.NewRecorder())
	cProvide.Request = httptest.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&ids=88", nil)
	cProvide.Request.Host = "127.0.0.1:8080"
	cProvide.Request.RemoteAddr = "127.0.0.1:54322"
	cProvide.Request.Header.Set("X-Forwarded-Host", " video.example.com:8080 , 127.0.0.1:3000")
	provideEvt := FromContext(cProvide, 5*time.Millisecond)
	if provideEvt == nil || provideEvt.Host != "video.example.com:8080" {
		t.Fatalf("expected provide event host video.example.com:8080, got %+v", provideEvt)
	}

	// 3. 不可信公网对端伪造 X-Forwarded-Host 时必须忽略
	cUntrusted, _ := gin.CreateTestContext(httptest.NewRecorder())
	cUntrusted.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	cUntrusted.Request.Host = "148.135.106.141:18080"
	cUntrusted.Request.RemoteAddr = "203.0.113.10:12345"
	cUntrusted.Request.Header.Set("X-Forwarded-Host", "evil.example.com")
	if got := utils.ResolveRequestHost(cUntrusted.Request); got != "148.135.106.141:18080" {
		t.Fatalf("expected untrusted X-Forwarded-Host ignored, got %q", got)
	}

	// 4. 可信代理未传或传入空值/纯逗号时回退 c.Request.Host
	cEmpty, _ := gin.CreateTestContext(httptest.NewRecorder())
	cEmpty.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	cEmpty.Request.Host = "127.0.0.1:8080"
	cEmpty.Request.RemoteAddr = "127.0.0.1:54323"
	cEmpty.Request.Header.Set("X-Forwarded-Host", " , 127.0.0.1:3000")
	if got := utils.ResolveRequestHost(cEmpty.Request); got != "127.0.0.1:8080" {
		t.Fatalf("expected fallback to Request.Host, got %q", got)
	}
}

func TestBuildPageEvent_ForwardUmamiEndToEnd(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ResetPageHitsForTest()
	t.Cleanup(ResetPageHitsForTest)
	appcfg.AnalyticsIPSalt = []byte("test-salt")

	var mu sync.Mutex
	var received []map[string]any
	umamiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		received = append(received, body)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(umamiSrv.Close)

	cfg := model.UmamiConfig{Enabled: true, Host: umamiSrv.URL, WebsiteId: "site-uuid-e2e"}

	// 公网 Host 经可信本地代理透传应通过回环过滤并剥离端口
	cPub, _ := gin.CreateTestContext(httptest.NewRecorder())
	cPub.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	cPub.Request.Host = "127.0.0.1:8080"
	cPub.Request.RemoteAddr = "127.0.0.1:54321"
	cPub.Request.Header.Set("X-Forwarded-Host", "148.135.106.141:3000")
	pubEvt := BuildPageEvent(cPub, types.TrackViewPayload{Action: types.ActionBrowse, Path: "/", DeviceId: "dev-pub"})

	// 真实 localhost 经代理透传仍须被 isLoopbackHost 过滤
	cLocal, _ := gin.CreateTestContext(httptest.NewRecorder())
	cLocal.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	cLocal.Request.Host = "127.0.0.1:8080"
	cLocal.Request.RemoteAddr = "127.0.0.1:54322"
	cLocal.Request.Header.Set("X-Forwarded-Host", "localhost:3000")
	localEvt := BuildPageEvent(cLocal, types.TrackViewPayload{Action: types.ActionBrowse, Path: "/", DeviceId: "dev-local"})

	telemetry.ForwardUmamiBatch(cfg, []*types.Event{pubEvt, localEvt})
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 1 {
		t.Fatalf("expected 1 forwarded event (localhost dropped), got %d: %+v", len(received), received)
	}
	payload := received[0]["payload"].(map[string]any)
	if payload["hostname"] != "148.135.106.141" || payload["website"] != "site-uuid-e2e" {
		t.Fatalf("unexpected forwarded umami payload: %+v", payload)
	}
}
