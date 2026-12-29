package collectctl

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestFetchTVBoxConfigSuccessAndUA(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var gotUA string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sites":[{"key":"k","name":"测试","type":1,"api":"https://a.test/vod"}]}`))
	}))
	defer ts.Close()

	router := gin.New()
	router.POST("/fetch", CollectHd.FetchTVBoxConfig)

	body, _ := json.Marshal(map[string]any{"url": ts.URL})
	req := httptest.NewRequest(http.MethodPost, "/fetch", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if gotUA != tvboxFetchUserAgent {
		t.Fatalf("expected UA %q, got %q", tvboxFetchUserAgent, gotUA)
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Content     string `json:"content"`
			ContentType string `json:"contentType"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode resp: %v", err)
	}
	if resp.Code != 0 {
		t.Fatalf("expected code 0, got %d body=%s", resp.Code, w.Body.String())
	}
	if !strings.Contains(resp.Data.Content, `"sites"`) {
		t.Fatalf("unexpected content: %s", resp.Data.Content)
	}
}

func TestFetchTVBoxConfigRejectsInvalidSchemeAndOversize(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte("a"), maxTVBoxFetchBytes+10))
	}))
	defer ts.Close()

	router := gin.New()
	router.POST("/fetch", CollectHd.FetchTVBoxConfig)

	// 1. 非法协议
	badReq := httptest.NewRequest(http.MethodPost, "/fetch", strings.NewReader(`{"url":"file:///etc/passwd"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badW := httptest.NewRecorder()
	router.ServeHTTP(badW, badReq)
	if !strings.Contains(badW.Body.String(), `"code":-1`) {
		t.Fatalf("expected error for invalid scheme, got %s", badW.Body.String())
	}

	// 2. 响应超过上限
	bigBody, _ := json.Marshal(map[string]any{"url": ts.URL})
	bigReq := httptest.NewRequest(http.MethodPost, "/fetch", bytes.NewReader(bigBody))
	bigReq.Header.Set("Content-Type", "application/json")
	bigW := httptest.NewRecorder()
	router.ServeHTTP(bigW, bigReq)
	if !strings.Contains(bigW.Body.String(), "2MB") {
		t.Fatalf("expected oversize error, got %s", bigW.Body.String())
	}
}

func TestFetchTVBoxConfigHTTPStatusError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer ts.Close()

	router := gin.New()
	router.POST("/fetch", CollectHd.FetchTVBoxConfig)

	body, _ := json.Marshal(map[string]any{"url": ts.URL})
	req := httptest.NewRequest(http.MethodPost, "/fetch", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), "HTTP 403") {
		t.Fatalf("expected HTTP 403 message, got %s", w.Body.String())
	}
}
