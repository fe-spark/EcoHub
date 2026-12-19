package router

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/middleware"
	"server/internal/model"
	"server/internal/siteops"
	"server/internal/user"
	"server/internal/utils"

	"fmt"
	"strings"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func TestRouterPermissions_SpiderClearAndSystemLogs(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis run: %v", err)
	}
	defer mr.Close()

	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	prevRdb := db.Rdb
	db.Rdb = rdb
	defer func() { db.Rdb = prevRdb }()

	dsn := fmt.Sprintf("file:router_%d?mode=memory&cache=shared&_busy_timeout=5000", time.Now().UnixNano())
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	_ = gdb.AutoMigrate(&model.User{})
	prevMdb := db.Mdb
	db.Mdb = gdb
	defer func() { db.Mdb = prevMdb }()

	adminUserID := uint(config.UserIdInitialVal)
	adminToken, err := utils.GenToken(adminUserID, "admin", model.UserRoleAdmin)
	if err != nil {
		t.Fatalf("gen admin token: %v", err)
	}
	if err := user.SaveUserToken(adminToken, adminUserID, model.UserRoleAdmin); err != nil {
		t.Fatalf("save admin token: %v", err)
	}

	normalUserID := uint(20002)
	normalToken, err := utils.GenToken(normalUserID, "editor", model.UserRoleNormal)
	if err != nil {
		t.Fatalf("gen normal token: %v", err)
	}
	if err := user.SaveUserToken(normalToken, normalUserID, model.UserRoleNormal); err != nil {
		t.Fatalf("save normal token: %v", err)
	}

	gdb.Create(&model.User{Model: gorm.Model{ID: adminUserID}, Role: model.UserRoleAdmin, Status: 0})
	gdb.Create(&model.User{Model: gorm.Model{ID: normalUserID}, Role: model.UserRoleNormal, Status: 0})

	r := SetupRouter()

	performReq := func(method, path, token string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		if token != "" {
			req.AddCookie(&http.Cookie{
				Name:  config.AuthCookieName,
				Value: token,
			})
		}
		r.ServeHTTP(w, req)
		return w
	}

	// 1. /api/manage/spider/clear/stats requires administrator access
	wNormalStats := performReq(http.MethodGet, "/api/manage/spider/clear/stats", normalToken)
	if wNormalStats.Code != http.StatusForbidden {
		t.Errorf("GET /api/manage/spider/clear/stats should forbid legacy normal user, got %d", wNormalStats.Code)
	}

	// 2. Destructive /api/manage/spider/clear MUST forbid non-admin
	wNormalClear := performReq(http.MethodPost, "/api/manage/spider/clear", normalToken)
	if wNormalClear.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/spider/clear should forbid normal user, got %d", wNormalClear.Code)
	}

	// 3. Reset progress stream is admin-only
	wNormalProg := performReq(http.MethodGet, "/api/manage/spider/clear/progress", normalToken)
	if wNormalProg.Code != http.StatusForbidden {
		t.Errorf("GET /api/manage/spider/clear/progress should forbid non-admin, got %d", wNormalProg.Code)
	}
	wAdminProg := performReq(http.MethodGet, "/api/manage/spider/clear/progress", adminToken)
	if wAdminProg.Code == http.StatusForbidden {
		t.Errorf("GET /api/manage/spider/clear/progress should allow admin, got %d", wAdminProg.Code)
	}

	// 4. Admin user should be allowed through to the stats endpoint
	wAdminClearStats := performReq(http.MethodGet, "/api/manage/spider/clear/stats", adminToken)
	if wAdminClearStats.Code == http.StatusForbidden {
		t.Errorf("GET /api/manage/spider/clear/stats should allow admin, got %d", wAdminClearStats.Code)
	}

	// 5. All /api/manage/integrations/* routes MUST forbid non-admin users (normal & visitor)
	for _, path := range []string{
		"/api/manage/integrations/sentry",
		"/api/manage/integrations/umami",
	} {
		if w := performReq(http.MethodGet, path, normalToken); w.Code != http.StatusForbidden {
			t.Errorf("GET %s should forbid normal user, got %d", path, w.Code)
		}
		if w := performReq(http.MethodPost, path, normalToken); w.Code != http.StatusForbidden {
			t.Errorf("POST %s should forbid normal user, got %d", path, w.Code)
		}
	}
	if w := performReq(http.MethodPost, "/api/manage/integrations/sentry/test", normalToken); w.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/integrations/sentry/test should forbid normal user, got %d", w.Code)
	}
	if w := performReq(http.MethodPost, "/api/manage/integrations/umami/test", normalToken); w.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/integrations/umami/test should forbid normal user, got %d", w.Code)
	}

	// 6. Admin user should be allowed through to integration admin endpoints
	for _, path := range []string{
		"/api/manage/integrations/sentry",
		"/api/manage/integrations/umami",
	} {
		if w := performReq(http.MethodGet, path, adminToken); w.Code == http.StatusForbidden || w.Code == http.StatusUnauthorized {
			t.Errorf("GET %s should allow admin, got %d", path, w.Code)
		}
	}

	// 7. System settings routes: system logs MUST forbid non-admin
	wNormalLogsDelta := performReq(http.MethodGet, "/api/manage/system/logs/delta", normalToken)
	if wNormalLogsDelta.Code != http.StatusForbidden {
		t.Errorf("GET /api/manage/system/logs/delta should forbid normal user, got %d", wNormalLogsDelta.Code)
	}
	wNormalLogsStream := performReq(http.MethodGet, "/api/manage/system/logs/stream", normalToken)
	if wNormalLogsStream.Code != http.StatusForbidden {
		t.Errorf("GET /api/manage/system/logs/stream should forbid normal user, got %d", wNormalLogsStream.Code)
	}

	// 8. Admin user allowed through to system logs
	wAdminLogsDelta := performReq(http.MethodGet, "/api/manage/system/logs/delta", adminToken)
	if wAdminLogsDelta.Code == http.StatusForbidden {
		t.Errorf("GET /api/manage/system/logs/delta should allow admin, got %d", wAdminLogsDelta.Code)
	}

	// 9. Notify routes: all notification configuration routes require an administrator
	wNormalNotifyGet := performReq(http.MethodGet, "/api/manage/notify/config", normalToken)
	if wNormalNotifyGet.Code != http.StatusForbidden {
		t.Errorf("GET /api/manage/notify/config should forbid legacy normal user, got %d", wNormalNotifyGet.Code)
	}
	wNormalNotifyUpdate := performReq(http.MethodPost, "/api/manage/notify/config", normalToken)
	if wNormalNotifyUpdate.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/notify/config should forbid normal user, got %d", wNormalNotifyUpdate.Code)
	}
	wNormalNotifyTest := performReq(http.MethodPost, "/api/manage/notify/config/test", normalToken)
	if wNormalNotifyTest.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/notify/config/test should forbid normal user, got %d", wNormalNotifyTest.Code)
	}

	// 10. Operational routes: legacy normal users cannot operate the backend
	wNormalBasicConfig := performReq(http.MethodPost, "/api/manage/config/basic", normalToken)
	if wNormalBasicConfig.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/config/basic should forbid normal user, got %d", wNormalBasicConfig.Code)
	}
	wNormalFilmDelete := performReq(http.MethodPost, "/api/manage/film/delete", normalToken)
	if wNormalFilmDelete.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/film/delete should forbid legacy normal user, got %d", wNormalFilmDelete.Code)
	}
	wNormalCollectSave := performReq(http.MethodPost, "/api/manage/collect/save", normalToken)
	if wNormalCollectSave.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/collect/save should forbid legacy normal user, got %d", wNormalCollectSave.Code)
	}
	wNormalTMDBApply := performReq(http.MethodPost, "/api/manage/tmdb/apply", normalToken)
	if wNormalTMDBApply.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/tmdb/apply should forbid legacy normal user, got %d", wNormalTMDBApply.Code)
	}
	wNormalTVBoxGet := performReq(http.MethodGet, "/api/manage/tvbox/config", normalToken)
	if wNormalTVBoxGet.Code != http.StatusForbidden {
		t.Errorf("GET /api/manage/tvbox/config should forbid legacy normal user, got %d", wNormalTVBoxGet.Code)
	}
	wNormalTVBoxPost := performReq(http.MethodPost, "/api/manage/tvbox/config", normalToken)
	if wNormalTVBoxPost.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/tvbox/config should forbid legacy normal user, got %d", wNormalTVBoxPost.Code)
	}
	// 11. The backend profile route requires an administrator
	wNormalUserProfile := performReq(http.MethodPost, "/api/manage/user/profile", normalToken)
	if wNormalUserProfile.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/user/profile should forbid legacy normal user, got %d", wNormalUserProfile.Code)
	}

	// 12. Visitors can read non-admin backend data but cannot mutate data or read admin-only endpoints
	visitorUserID := uint(20003)
	visitorToken, _ := utils.GenToken(visitorUserID, "guest", model.UserRoleVisitor)
	_ = user.SaveUserToken(visitorToken, visitorUserID, model.UserRoleVisitor)
	gdb.Create(&model.User{Model: gorm.Model{ID: visitorUserID}, Role: model.UserRoleVisitor, Status: 0})

	wVisitorTVBoxGet := performReq(http.MethodGet, "/api/manage/tvbox/config", visitorToken)
	if wVisitorTVBoxGet.Code != http.StatusOK {
		t.Errorf("GET /api/manage/tvbox/config should allow visitor read, got %d", wVisitorTVBoxGet.Code)
	}
	wVisitorTVBoxPost := performReq(http.MethodPost, "/api/manage/tvbox/config", visitorToken)
	if wVisitorTVBoxPost.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/tvbox/config should forbid visitor, got %d", wVisitorTVBoxPost.Code)
	}

	wVisitorFilmSave := performReq(http.MethodPost, "/api/manage/film/save", visitorToken)
	if wVisitorFilmSave.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/film/save should forbid visitor, got %d", wVisitorFilmSave.Code)
	}
	wVisitorTMDBApply := performReq(http.MethodPost, "/api/manage/tmdb/apply", visitorToken)
	if wVisitorTMDBApply.Code != http.StatusForbidden {
		t.Errorf("POST /api/manage/tmdb/apply should forbid visitor, got %d", wVisitorTMDBApply.Code)
	}
	for _, path := range []string{
		"/api/manage/integrations/sentry",
		"/api/manage/integrations/umami",
		"/api/manage/proxy/config",
		"/api/manage/notify/config",
		"/api/manage/config/access",
		"/api/manage/config/media-proxy",
		"/api/manage/config/danmaku",
		"/api/manage/config/tip",
		"/api/manage/config/notice",
	} {
		if w := performReq(http.MethodGet, path, visitorToken); w.Code != http.StatusForbidden {
			t.Errorf("GET %s should forbid visitor, got %d", path, w.Code)
		}
	}
	if err := gdb.AutoMigrate(&model.LiveSource{}, &model.LiveChannel{}); err != nil {
		t.Fatalf("AutoMigrate LiveSource/LiveChannel failed: %v", err)
	}
	src := model.LiveSource{Name: "private-iptv", Kind: "m3u", URI: "https://example.test/iptv?token=secret", Content: "#EXTM3U\nhttps://example.test/stream"}
	if err := gdb.Create(&src).Error; err != nil {
		t.Fatalf("seed LiveSource failed: %v", err)
	}
	if err := gdb.Create(&model.LiveChannel{SourceID: src.ID, GroupName: "CCTV", Name: "CCTV1", NormName: "cctv1", StreamURL: "https://example.test/live.m3u8?token=secret-stream"}).Error; err != nil {
		t.Fatalf("seed LiveChannel failed: %v", err)
	}
	wVisitorLive := performReq(http.MethodGet, "/api/manage/live/sources", visitorToken)
	if wVisitorLive.Code != http.StatusOK {
		t.Fatalf("GET /api/manage/live/sources should allow visitor read, got %d", wVisitorLive.Code)
	}
	if body := wVisitorLive.Body.String(); strings.Contains(body, "secret") || strings.Contains(body, "#EXTM3U") {
		t.Errorf("GET /api/manage/live/sources leaked URI or content to visitor: %s", body)
	}
	wVisitorChannels := performReq(http.MethodGet, fmt.Sprintf("/api/manage/live/channels?sourceId=%d", src.ID), visitorToken)
	if wVisitorChannels.Code != http.StatusOK {
		t.Fatalf("GET /api/manage/live/channels should allow visitor read, got %d", wVisitorChannels.Code)
	}
	if body := wVisitorChannels.Body.String(); strings.Contains(body, "secret-stream") {
		t.Errorf("GET /api/manage/live/channels leaked streamUrl to visitor: %s", body)
	}
}

func TestGETWithoutBodySurvivesReadDeadline(t *testing.T) {
	const readTimeout = 80 * time.Millisecond
	const handlerWait = 250 * time.Millisecond

	mux := http.NewServeMux()
	mux.HandleFunc("/api/film/danmaku", func(w http.ResponseWriter, r *http.Request) {
		applyRequestDeadlines(w, r, readTimeout, 2*time.Second)
		if r.URL.Query().Get("fast") == "1" {
			if err := r.Context().Err(); err != nil {
				_, _ = io.WriteString(w, "请求已取消")
				return
			}
			_, _ = io.WriteString(w, "ok")
			return
		}
		timer := time.NewTimer(handlerWait)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
			_, _ = io.WriteString(w, "请求已取消")
		case <-timer.C:
			_, _ = io.WriteString(w, "ok")
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	client := srv.Client()
	client.Timeout = 2 * time.Second
	if tr, ok := client.Transport.(*http.Transport); ok {
		tr.MaxIdleConnsPerHost = 1
	}

	assertOK := func(url string) {
		t.Helper()
		resp, err := client.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != "ok" {
			t.Fatalf("GET %s body=%q, want ok", url, body)
		}
	}

	// 首次慢 GET 超过 readTimeout 不触发取消，且后续复用同一 Keep-Alive 连接也不受影响
	assertOK(srv.URL + "/api/film/danmaku")
	assertOK(srv.URL + "/api/film/danmaku?fast=1")
}

func TestRouterHealthAndMaintenanceGate(t *testing.T) {
	t.Cleanup(func() { MarkServerReady() })

	r := SetupRouter()
	doReq := func(method, path string) (*httptest.ResponseRecorder, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var payload map[string]any
		if w.Body.Len() > 0 {
			_ = json.Unmarshal(w.Body.Bytes(), &payload)
		}
		return w, payload
	}

	// 1. 启动初始化未完成前，/api/health 与所有业务路由均返回 503
	MarkServerStarting()
	wHealth, bodyHealth := doReq(http.MethodGet, "/api/health")
	if wHealth.Code != http.StatusServiceUnavailable || bodyHealth["phase"] != "starting" || bodyHealth["ready"] != false {
		t.Fatalf("starting /api/health got status=%d body=%v", wHealth.Code, bodyHealth)
	}
	if wBasic, _ := doReq(http.MethodGet, "/api/config/basic"); wBasic.Code != http.StatusServiceUnavailable {
		t.Fatalf("starting /api/config/basic should return 503, got %d", wBasic.Code)
	}

	// 2. 初始化就绪后，GET/HEAD /api/health 返回 200
	MarkServerReady()
	wReady, bodyReady := doReq(http.MethodGet, "/api/health")
	if wReady.Code != http.StatusOK || bodyReady["phase"] != "ready" || bodyReady["ready"] != true {
		t.Fatalf("ready /api/health got status=%d body=%v", wReady.Code, bodyReady)
	}
	if wHead, _ := doReq(http.MethodHead, "/api/health"); wHead.Code != http.StatusOK {
		t.Fatalf("ready HEAD /api/health want 200, got %d", wHead.Code)
	}

	// 3. 运行期维护锁激活时，/api/health 返回 503 maintenance 且拦截业务路由
	unlock, ok := siteops.TryLockSiteMaintenance()
	if !ok {
		t.Fatal("failed to lock site maintenance")
	}
	wMaint, bodyMaint := doReq(http.MethodGet, "/api/health")
	if wMaint.Code != http.StatusServiceUnavailable || bodyMaint["phase"] != "maintenance" {
		t.Fatalf("maintenance /api/health got status=%d body=%v", wMaint.Code, bodyMaint)
	}
	if wHome, _ := doReq(http.MethodGet, "/api/home"); wHome.Code != http.StatusServiceUnavailable {
		t.Fatalf("maintenance /api/home should return 503, got %d", wHome.Code)
	}
	unlock()

	// 4. 优雅退出阶段，/api/health 返回 503 stopping
	MarkServerStopping()
	wStop, bodyStop := doReq(http.MethodGet, "/api/health")
	if wStop.Code != http.StatusServiceUnavailable || bodyStop["phase"] != "stopping" {
		t.Fatalf("stopping /api/health got status=%d body=%v", wStop.Code, bodyStop)
	}
}

func TestCors_ExposesAdFilterRemovedHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.Cors())
	r.GET("/api/hls/clean", func(c *gin.Context) {
		c.Header("X-AdFilter-Removed", "2,10.0")
		c.String(http.StatusOK, "#EXTM3U\n")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/hls/clean", nil)
	req.Host = "example.com"
	req.Header.Set("Origin", "http://example.com")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	exposed := rec.Header().Get("Access-Control-Expose-Headers")
	if !strings.Contains(exposed, "X-AdFilter-Removed") {
		t.Fatalf("expected Access-Control-Expose-Headers to contain X-AdFilter-Removed, got %q", exposed)
	}
}
