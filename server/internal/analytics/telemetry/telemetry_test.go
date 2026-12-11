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
}
