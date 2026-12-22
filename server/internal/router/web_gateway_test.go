package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server/internal/analytics/ingest"
	"server/internal/analytics/types"
	appcfg "server/internal/config"

	"github.com/gin-gonic/gin"
)

func TestNewWebGatewayHandler_RoutingAndForwardHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ingest.ResetPageHitsForTest()
	t.Cleanup(ingest.ResetPageHitsForTest)
	appcfg.AnalyticsIPSalt = []byte("test-salt")

	var webGotHost, webGotXFF, webGotXFH, webGotXFP, webGotPath string
	webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webGotHost = r.Host
		webGotXFF = r.Header.Get("X-Forwarded-For")
		webGotXFH = r.Header.Get("X-Forwarded-Host")
		webGotXFP = r.Header.Get("X-Forwarded-Proto")
		webGotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("web-ok"))
	}))
	t.Cleanup(webSrv.Close)

	var apiEvt *types.Event
	apiEngine := gin.New()
	_ = apiEngine.SetTrustedProxies([]string{"127.0.0.1", "::1"})
	apiEngine.POST("/api/stats/view", func(c *gin.Context) {
		apiEvt = ingest.BuildPageEvent(c, types.TrackViewPayload{Action: types.ActionBrowse, Path: "/"})
		c.String(http.StatusOK, "api-ok")
	})

	gw, err := NewWebGatewayHandler(apiEngine, webSrv.URL)
	if err != nil {
		t.Fatalf("NewWebGatewayHandler failed: %v", err)
	}

	// 1. /api/* 直接进入 Go 业务路由，保留真实客户端公网 IP 与原始 Host
	apiReq := httptest.NewRequest(http.MethodPost, "/api/stats/view", nil)
	apiReq.Host = "148.135.106.141:3000"
	apiReq.RemoteAddr = "203.0.113.42:50001"
	apiW := httptest.NewRecorder()
	gw.ServeHTTP(apiW, apiReq)
	if apiW.Code != http.StatusOK || apiW.Body.String() != "api-ok" {
		t.Fatalf("unexpected api response: %d %q", apiW.Code, apiW.Body.String())
	}
	if apiEvt == nil || apiEvt.ClientIP != "203.0.113.42" || apiEvt.Host != "148.135.106.141:3000" {
		t.Fatalf("expected real ClientIP and Host preserved, got %+v", apiEvt)
	}

	// 2. 页面请求转发至 Next.js，公网直连时丢弃伪造的 X-Forwarded-* 并写入真实 IP、Host 与协议
	pageReq := httptest.NewRequest(http.MethodGet, "/play?id=12", nil)
	pageReq.Host = "148.135.106.141:3000"
	pageReq.RemoteAddr = "203.0.113.88:50002"
	pageReq.Header.Set("X-Forwarded-For", "1.2.3.4")
	pageReq.Header.Set("X-Forwarded-Host", "evil.example.com")
	pageReq.Header.Set("X-Forwarded-Proto", "https")
	pageW := httptest.NewRecorder()
	gw.ServeHTTP(pageW, pageReq)
	if pageW.Code != http.StatusOK || pageW.Body.String() != "web-ok" {
		t.Fatalf("unexpected web response: %d %q", pageW.Code, pageW.Body.String())
	}
	if webGotPath != "/play" || webGotHost != "148.135.106.141:3000" || webGotXFH != "148.135.106.141:3000" || webGotXFF != "203.0.113.88" || webGotXFP != "http" {
		t.Fatalf("unexpected web forwarded headers: path=%q host=%q xfh=%q xff=%q xfp=%q",
			webGotPath, webGotHost, webGotXFH, webGotXFF, webGotXFP)
	}

	// 3. 经多级可信反代进入的页面请求保留 X-Forwarded-For 链、X-Forwarded-Host 与 X-Forwarded-Proto 首段
	proxyReq := httptest.NewRequest(http.MethodGet, "/manage", nil)
	proxyReq.Host = "127.0.0.1:3000"
	proxyReq.RemoteAddr = "127.0.0.1:50003"
	proxyReq.Header.Set("X-Forwarded-For", "198.51.100.7")
	proxyReq.Header.Set("X-Forwarded-Host", "eco.example.com")
	proxyReq.Header.Set("X-Forwarded-Proto", "https, http")
	proxyW := httptest.NewRecorder()
	gw.ServeHTTP(proxyW, proxyReq)
	if webGotXFH != "eco.example.com" || webGotXFP != "https" || !strings.HasPrefix(webGotXFF, "198.51.100.7") {
		t.Fatalf("expected trusted proxy headers preserved: xfh=%q xfp=%q xff=%q", webGotXFH, webGotXFP, webGotXFF)
	}

	// 4. 非 /api/ 前缀相近路径不误判为 API，正常走前端反代
	nearReq := httptest.NewRequest(http.MethodGet, "/apiv2", nil)
	nearReq.RemoteAddr = "203.0.113.99:50004"
	nearW := httptest.NewRecorder()
	gw.ServeHTTP(nearW, nearReq)
	if nearW.Code != http.StatusOK || webGotPath != "/apiv2" {
		t.Fatalf("expected /apiv2 proxied to web, got code=%d path=%q", nearW.Code, webGotPath)
	}
}

func TestNewWebGatewayHandler_Errors(t *testing.T) {
	if _, err := NewWebGatewayHandler(nil, "http://127.0.0.1:23000"); err == nil {
		t.Fatal("expected error for nil apiHandler")
	}
	if _, err := NewWebGatewayHandler(http.NotFoundHandler(), "://bad"); err == nil {
		t.Fatal("expected error for invalid webUpstream")
	}

	// 上游未启动时返回 503
	closedSrv := httptest.NewServer(http.NotFoundHandler())
	closedURL := closedSrv.URL
	closedSrv.Close()

	gw, err := NewWebGatewayHandler(http.NotFoundHandler(), closedURL)
	if err != nil {
		t.Fatalf("NewWebGatewayHandler failed: %v", err)
	}
	w := httptest.NewRecorder()
	gw.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when web upstream unreachable, got %d", w.Code)
	}
}
