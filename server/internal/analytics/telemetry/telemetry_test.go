package telemetry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"server/internal/analytics/config"
	"server/internal/analytics/types"
	"server/internal/model"
)

func TestParseSentryDSN(t *testing.T) {
	parsed, err := ParseSentryDSN("https://abc123@o456.ingest.sentry.io/789")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if parsed.StoreURL != "https://o456.ingest.sentry.io/api/789/store/" || parsed.PublicKey != "abc123" || parsed.ProjectID != "789" {
		t.Fatalf("unexpected parsed dsn: %+v", parsed)
	}

	prefixed, err := ParseSentryDSN("https://key1@sentry.example.com/sub/42/")
	if err != nil {
		t.Fatalf("unexpected error for prefixed dsn: %v", err)
	}
	if prefixed.StoreURL != "https://sentry.example.com/sub/api/42/store/" {
		t.Fatalf("unexpected prefixed storeUrl: %s", prefixed.StoreURL)
	}

	for _, bad := range []string{"", "not-a-url", "https://sentry.example.com/42", "https://key@sentry.example.com"} {
		if _, err := ParseSentryDSN(bad); err == nil {
			t.Fatalf("expected error for invalid dsn %q", bad)
		}
	}
}

func TestSendSentryAndUmamiTest(t *testing.T) {
	var sentryAuth string
	var sentryBody map[string]any
	sentrySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/99/store/" {
			t.Fatalf("unexpected sentry path: %s", r.URL.Path)
		}
		sentryAuth = r.Header.Get("X-Sentry-Auth")
		_ = json.NewDecoder(r.Body).Decode(&sentryBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer sentrySrv.Close()

	dsn := "http://pub_key@" + sentrySrv.Listener.Addr().String() + "/99"
	if err := SendSentryTest(model.SentryConfig{Enabled: true, DSN: dsn, Environment: "staging"}); err != nil {
		t.Fatalf("SendSentryTest failed: %v", err)
	}
	if sentryAuth == "" || sentryBody["environment"] != "staging" {
		t.Fatalf("unexpected sentry request auth=%q body=%v", sentryAuth, sentryBody)
	}

	var umamiPath string
	var umamiUA string
	var umamiBody map[string]any
	umamiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		umamiPath = r.URL.Path
		umamiUA = r.Header.Get("User-Agent")
		_ = json.NewDecoder(r.Body).Decode(&umamiBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer umamiSrv.Close()

	if err := SendUmamiTest(model.UmamiConfig{Enabled: true, WebsiteId: "site-uuid-123", Host: umamiSrv.URL}); err != nil {
		t.Fatalf("SendUmamiTest failed: %v", err)
	}
	payloadMap, _ := umamiBody["payload"].(map[string]any)
	if umamiPath != "/api/send" || umamiUA == "" || payloadMap["website"] != "site-uuid-123" || payloadMap["name"] != "ecohub_test" {
		t.Fatalf("unexpected umami send path=%q ua=%q body=%v", umamiPath, umamiUA, umamiBody)
	}
}

func TestForwardUmamiBatch(t *testing.T) {
	var received []map[string]any
	umamiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/send" {
			t.Fatalf("expected /api/send, got %s", r.URL.Path)
		}
		var item map[string]any
		_ = json.NewDecoder(r.Body).Decode(&item)
		received = append(received, item)
		w.WriteHeader(http.StatusOK)
	}))
	defer umamiSrv.Close()

	prev := config.CurrentConfig()
	t.Cleanup(func() { config.SyncRuntime(prev) })

	cfg := model.AnalyticsConfig{
		Umami: model.UmamiConfig{
			Enabled:   true,
			WebsiteId: "site-uuid-456",
			Host:      umamiSrv.URL,
		},
	}
	config.SyncRuntime(cfg)
	if !config.IsCollecting() {
		t.Fatal("expected IsCollecting() true when Umami enabled")
	}

	ForwardUmamiBatch(config.CurrentConfig().Umami, []*types.Event{
		{
			Ts:         time.Unix(1700000000, 0),
			Action:     types.ActionPlay,
			ClientType: "tvbox",
			Method:     http.MethodGet,
			Path:       "/api/provide/vod",
			Host:       "video.example.com:8080",
			Status:     200,
			LatencyMs:  42,
			Resource:   "1024",
		},
	})
	if len(received) != 1 {
		t.Fatalf("expected 1 umami event, got %d", len(received))
	}
	p := received[0]["payload"].(map[string]any)
	if p["name"] != "ecohub_play" || p["hostname"] != "video.example.com" || p["website"] != "site-uuid-456" {
		t.Fatalf("unexpected umami payload: %+v", p)
	}
}

func TestBuildUmamiPayloadScreenAndPublicIP(t *testing.T) {
	got := buildUmamiPayload("site", &types.Event{
		Action:   types.ActionBrowse,
		Path:     "/",
		Host:     "example.com",
		Screen:   " 1920x1080 ",
		ClientIP: "203.0.113.10",
	})
	p := got["payload"].(map[string]any)
	if p["screen"] != "1920x1080" || p["ip"] != "203.0.113.10" {
		t.Fatalf("expected screen and public ip, got %+v", p)
	}

	dropped := buildUmamiPayload("site", &types.Event{
		Action:   types.ActionBrowse,
		Path:     "/",
		Screen:   "nope",
		ClientIP: "192.168.1.8",
	})
	dp := dropped["payload"].(map[string]any)
	if _, ok := dp["screen"]; ok {
		t.Fatalf("junk screen should be dropped: %+v", dp)
	}
	if _, ok := dp["ip"]; ok {
		t.Fatalf("private ip should be dropped: %+v", dp)
	}
	if publicClientIP("127.0.0.1") != "" || publicClientIP("::1") != "" || publicClientIP("10.1.2.3") != "" {
		t.Fatal("loopback and private addresses must not be forwarded")
	}
	if _, hasID := buildUmamiPayload("site", &types.Event{Action: types.ActionBrowse, Path: "/", IPPreview: "203.0.113.x"})["payload"].(map[string]any)["id"]; hasID {
		t.Fatal("IPPreview must not be used as distinct id fallback")
	}
}

func TestUmamiFilteringAndValidation(t *testing.T) {
	for _, host := range []string{"http://169.254.169.254", "http://0.0.0.0:3000", "http://metadata.google.internal"} {
		if err := ValidateUmamiConfig(model.UmamiConfig{Enabled: true, Host: host, WebsiteId: "site"}); err == nil {
			t.Fatalf("expected host %s rejected", host)
		}
	}
	for _, host := range []string{"http://10.0.0.5:3000", "http://umami:3000", "https://umami.example.com"} {
		if err := ValidateUmamiConfig(model.UmamiConfig{Enabled: true, Host: host, WebsiteId: "site"}); err != nil {
			t.Fatalf("expected host %s allowed, got %v", host, err)
		}
	}
	if err := ValidateUmamiConfig(model.UmamiConfig{Enabled: true, Host: "ftp://umami.example.com", WebsiteId: "site"}); err == nil {
		t.Fatal("expected non-http scheme rejected")
	}
	// 开启代理时局域网/容器服务名自动直连，公网地址走代理
	if tr := newHTTPClient(true, "http://127.0.0.1:7890", "http://umami:3000/api/send", 0).Transport; tr != newHTTPClient(false, "", "http://umami:3000/api/send", 0).Transport {
		t.Fatal("expected docker service host to bypass proxy")
	}

	dropped := []*types.Event{
		{Action: types.ActionConfig, Status: 404, Path: "/api/provide/app"},
		{Action: types.ActionProvide, Status: 200, Path: "/api/provide/vod"},
		{Action: types.ActionSearch, Status: 200, ClientType: "crawler", Resource: "abc"},
		{Action: types.ActionBrowse, Status: 200, Host: "127.0.0.1:8080", Path: "/"},
		{Action: types.ActionBrowse, Status: 200, UserAgent: "EcoHub-SSR", Path: "/"},
		{Action: types.ActionSearch, Status: 200, ClientType: "tvbox", Resource: "⚠️ 没取到剧集列表(看详情里的自检)"},
	}
	for i, evt := range dropped {
		if shouldForwardUmamiEvent(evt) {
			t.Fatalf("case %d should be filtered out: %+v", i, evt)
		}
	}
	if !shouldForwardUmamiEvent(&types.Event{Action: types.ActionPlay, Status: 200, ClientType: "web", Host: "eco.fe-spark.cn", Path: "/play"}) {
		t.Fatal("valid web play event must be forwarded")
	}

	playPayload := buildUmamiPayload("site", &types.Event{
		Action:            types.ActionPlay,
		ClientType:        "web",
		Path:              "/play?id=101",
		PageTitle:         "EcoHub",
		Resource:          "101",
		ResourceTitle:     "沙丘2",
		ResourceCat:       "科幻片",
		ResourceRootCat:   "电影",
		CollectSourceId:   "feifan",
		CollectSourceName: "非凡资源",
	})["payload"].(map[string]any)
	playData := playPayload["data"].(map[string]any)
	if playPayload["title"] != "沙丘2" || playData["collect_source"] != "feifan" || playData["play_source"] != "非凡资源" || playData["resource_cat"] != "科幻片" || playData["resource_root_cat"] != "电影" {
		t.Fatalf("unexpected play payload metadata: payload=%+v data=%+v", playPayload, playData)
	}

	classifyPayload := buildUmamiPayload("site", &types.Event{
		Action:      types.ActionClassify,
		Resource:    "3",
		ResourceCat: "动漫",
	})["payload"].(map[string]any)
	if classifyPayload["title"] != "动漫" {
		t.Fatalf("expected classify title 动漫, got %+v", classifyPayload)
	}

	// 禁止跟随 302 重定向，防止通过跳转绕过受限地址拦截
	redirectTargetHit := false
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectTargetHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()
	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetSrv.URL, http.StatusFound)
	}))
	defer redirectSrv.Close()
	if err := SendUmamiTest(model.UmamiConfig{Enabled: true, Host: redirectSrv.URL, WebsiteId: "site"}); err == nil {
		t.Fatal("expected 302 redirect rejected by Umami client")
	}
	if redirectTargetHit {
		t.Fatal("Umami client must not follow HTTP redirects")
	}
}
