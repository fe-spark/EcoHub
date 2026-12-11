package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server/internal/analytics/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/testutil"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupHandlerEnv(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.AnalyticsConfigRecord{}); err != nil {
		t.Fatal(err)
	}

	prevRdb, prevMdb := db.Rdb, db.Mdb
	db.Rdb, db.Mdb = rdb, gdb
	t.Cleanup(func() { db.Rdb, db.Mdb = prevRdb, prevMdb })
}

func TestSplitIntegrationHandlersAndTrackView(t *testing.T) {
	setupHandlerEnv(t)
	prev := config.CurrentConfig()
	t.Cleanup(func() { config.SyncRuntime(prev) })

	// 1. 单独更新 Sentry 配置
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	sBody, _ := json.Marshal(model.SentryConfig{
		Enabled:     true,
		DSN:         "https://key@sentry.example.com/1",
		Environment: "prod",
	})
	c1.Request = httptest.NewRequest(http.MethodPost, "/api/manage/integrations/sentry", bytes.NewReader(sBody))
	c1.Request.Header.Set("Content-Type", "application/json")
	Handler.UpdateSentryConfig(c1)
	if w1.Code != http.StatusOK || !config.CurrentConfig().Sentry.Enabled {
		t.Fatalf("expected UpdateSentryConfig ok, code=%d body=%s", w1.Code, w1.Body.String())
	}

	// 2. 单独更新 Umami 配置，且不能覆盖 Sentry
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	uBody, _ := json.Marshal(model.UmamiConfig{
		Enabled:   true,
		WebsiteId: "site-uuid-split-123",
		Host:      "https://cloud.umami.is",
	})
	c2.Request = httptest.NewRequest(http.MethodPost, "/api/manage/integrations/umami", bytes.NewReader(uBody))
	c2.Request.Header.Set("Content-Type", "application/json")
	Handler.UpdateUmamiConfig(c2)
	if w2.Code != http.StatusOK || !config.IsCollecting() || !config.CurrentConfig().Sentry.Enabled {
		t.Fatalf("expected UpdateUmamiConfig ok without losing Sentry, code=%d cfg=%+v", w2.Code, config.CurrentConfig())
	}

	// 3. 读取两个独立接口与 TrackView
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodGet, "/api/manage/integrations/sentry", nil)
	Handler.GetSentryConfig(c3)
	if w3.Code != http.StatusOK || !strings.Contains(w3.Body.String(), "sentry.example.com") {
		t.Fatalf("expected GetSentryConfig saved dsn, body=%s", w3.Body.String())
	}

	w4 := httptest.NewRecorder()
	c4, _ := gin.CreateTestContext(w4)
	c4.Request = httptest.NewRequest(http.MethodGet, "/api/manage/integrations/umami", nil)
	Handler.GetUmamiConfig(c4)
	if w4.Code != http.StatusOK || !strings.Contains(w4.Body.String(), "site-uuid-split-123") {
		t.Fatalf("expected GetUmamiConfig saved websiteId, body=%s", w4.Body.String())
	}

	w5 := httptest.NewRecorder()
	c5, _ := gin.CreateTestContext(w5)
	c5.Request = httptest.NewRequest(http.MethodPost, "/api/stats/view", strings.NewReader(`{"action":"browse","path":"/"}`))
	c5.Request.Header.Set("Content-Type", "application/json")
	Handler.TrackView(c5)
	if w5.Code != http.StatusOK {
		t.Fatalf("expected TrackView 200, got %d", w5.Code)
	}
}
