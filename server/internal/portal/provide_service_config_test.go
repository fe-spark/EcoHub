package portal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/repobase"
	"server/internal/sourcecatalog"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"server/internal/model"
)

func TestProvideService_GetTVBoxConfig_PrimarySites(t *testing.T) {
	gdb := setupFilmServiceTestDB(t)
	if err := gdb.Create(&[]model.FilmSource{
		{Id: "src_b", Name: "乙站", Uri: "https://b.example/api", State: true, Sort: 2},
		{Id: "src_off", Name: "停用站", Uri: "https://off.example/api", State: false, Sort: 1},
		{Id: "src_a", Name: "甲站", Uri: "https://a.example/api", State: true, Sort: 0},
	}).Error; err != nil {
		t.Fatalf("sources: %v", err)
	}

	res, err := ProvideSvc.buildTVBoxConfig("http://127.0.0.1:8080", "", model.SubscriptionLegacy)
	if err != nil {
		t.Fatalf("GetTVBoxConfig 失败: %v", err)
	}
	sites, ok := res["sites"].([]map[string]any)
	if !ok || len(sites) != 1 {
		t.Fatalf("应只有主站，实际: %+v", res["sites"])
	}
	if sites[0]["key"] != "source_src_a" || sites[0]["name"] != "EcoHub" {
		t.Fatalf("未配置站名时应为 EcoHub，实际: %+v", sites[0])
	}
	if err := repobase.SaveSiteBasic(model.BasicConfig{SiteName: "ECOHUB私人影库"}); err != nil {
		t.Fatal(err)
	}
	named, err := ProvideSvc.buildTVBoxConfig("http://127.0.0.1:8080", "", model.SubscriptionLegacy)
	if err != nil {
		t.Fatalf("GetTVBoxConfig 失败: %v", err)
	}
	namedSites, _ := named["sites"].([]map[string]any)
	if len(namedSites) != 1 || namedSites[0]["name"] != "ECOHUB私人影库" || namedSites[0]["key"] != "source_src_a" {
		t.Fatalf("应使用网站名称，实际: %+v", namedSites)
	}
	api, _ := sites[0]["api"].(string)
	if !strings.Contains(api, "/api/provide/vod") || strings.Contains(api, "source=") || strings.Contains(api, "b.example") {
		t.Fatalf("主站 api = %v", api)
	}
	for _, site := range sites {
		name, _ := site["name"].(string)
		if strings.Contains(name, "全量") {
			t.Fatalf("不应再有全量站点: %s", name)
		}
	}

	// 开启私有模式且密钥匹配时，输出携带合法 key
	if err := repobase.SaveSiteBasic(model.BasicConfig{
		SiteName:      "ECOHUB私人影库",
		PrivateAccess: true,
	}); err != nil {
		t.Fatal(err)
	}
	withKey, err := ProvideSvc.buildTVBoxConfig("https://movie.example.com/", "mysecretkey", model.SubscriptionLegacy)
	if err != nil {
		t.Fatalf("GetTVBoxConfig 失败: %v", err)
	}
	keyed, _ := withKey["sites"].([]map[string]any)
	keyedAPI, _ := keyed[0]["api"].(string)
	if !strings.Contains(keyedAPI, "key=mysecretkey") || strings.Contains(keyedAPI, "source=") {
		t.Fatalf("api 应只携带 key，实际: %v", keyedAPI)
	}
}

func TestProvideService_GetAppSourceConfig(t *testing.T) {
	setupFilmServiceTestDB(t)
	res, err := ProvideSvc.buildAppSourceConfig("https://movie.example.com/", "")
	if err != nil {
		t.Fatalf("GetAppSourceConfig 失败: %v", err)
	}

	if code, _ := res["code"].(int); code != 1 {
		t.Errorf("code 应为 1，实际: %v", code)
	}

	data, ok := res["data"].(map[string]any)
	if !ok {
		t.Fatalf("data 应为 map，实际: %+v", res["data"])
	}

	if status, _ := data["status"].(string); status != "online" {
		t.Errorf("status 应为 online，实际: %v", status)
	}
	if siteURL, _ := data["site_url"].(string); siteURL != "https://movie.example.com" {
		t.Errorf("site_url 应规范去除尾部斜杠，实际: %v", siteURL)
	}
	if liveURL, _ := data["live_url"].(string); liveURL != "https://movie.example.com/api/provide/live" {
		t.Errorf("公开模式 live_url 异常，实际: %v", liveURL)
	}

	// 私有化且密钥匹配时，live_url 必须附带 key
	if err := repobase.SaveSiteBasic(model.BasicConfig{
		SiteName:      "ECOHUB私人影库",
		PrivateAccess: true,
	}); err != nil {
		t.Fatal(err)
	}
	privRes, err := ProvideSvc.buildAppSourceConfig("https://movie.example.com/", "mysecretkey")
	if err != nil {
		t.Fatalf("私有模式 GetAppSourceConfig 失败: %v", err)
	}
	privData, _ := privRes["data"].(map[string]any)
	if liveURL, _ := privData["live_url"].(string); liveURL != "https://movie.example.com/api/provide/live?key=mysecretkey" {
		t.Fatalf("私有模式 live_url 应携带 key，实际: %v", liveURL)
	}
}

func TestProvideService_GetVodList_EmptyWhenNoPrimarySource(t *testing.T) {
	gdb := setupFilmServiceTestDB(t)
	if err := gdb.AutoMigrate(model.AllModels...); err != nil {
		t.Fatal(err)
	}
	gdb.Create(&model.FilmSource{Id: "src_off", Name: "停用站", Uri: "https://off.example/api", State: false, Sort: 0})
	gdb.Create(&model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{Mid: 701, FirstSourceId: "src_off"},
		FilmIndexContent:  model.FilmIndexContent{Name: "停用站泄漏影片"},
	})
	_ = sourcecatalog.RefreshCollectSourceCatalog()

	cur, pages, total, list, err := ProvideSvc.GetVodList(0, 0, 1, "停用", 0, "", "", "", "", "", 20)
	if err != nil {
		t.Fatalf("GetVodList failed: %v", err)
	}
	if cur != 1 || pages != 1 || total != 0 || len(list) != 0 {
		t.Fatalf("expected empty list when no primary source, got cur=%d pages=%d total=%d list=%+v", cur, pages, total, list)
	}
}

func TestResolveProvideBaseURL_PreferSiteURLWithNonStandardPort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	gdb := setupFilmServiceTestDB(t)
	if err := gdb.Create(&model.FilmSource{
		Id: "src_a", Name: "主站", Uri: "https://a.example/api", State: true, Sort: 0,
	}).Error; err != nil {
		t.Fatalf("create source: %v", err)
	}
	_ = sourcecatalog.RefreshCollectSourceCatalog()

	// 未配置 SiteURL 时回退到请求头 Host + X-Forwarded-Proto
	w1 := httptest.NewRecorder()
	c1, _ := gin.CreateTestContext(w1)
	c1.Request = httptest.NewRequest(http.MethodGet, "/api/provide/tvbox", nil)
	c1.Request.RemoteAddr = "127.0.0.1:12345"
	c1.Request.Host = "eco.example.test"
	c1.Request.Header.Set("X-Forwarded-Proto", "https")

	got1, err := resolveProvideBaseURL(c1)
	if err != nil || got1 != "https://eco.example.test" {
		t.Fatalf("without SiteURL expected https://eco.example.test, got %q err=%v", got1, err)
	}

	// 配置带非标准端口（及多余子路径）的 SiteURL 后，即使反代 Host 丢失端口，仍使用完整 SiteURL 的 origin
	if err := repobase.SaveSiteBasic(model.BasicConfig{
		SiteName: "EcoHub",
		SiteURL:  "https://eco.example.test:8443/ecohub",
	}); err != nil {
		t.Fatalf("save site basic: %v", err)
	}

	got2, err := resolveProvideBaseURL(c1)
	if err != nil || got2 != "https://eco.example.test:8443" {
		t.Fatalf("with SiteURL expected https://eco.example.test:8443, got %q err=%v", got2, err)
	}

	// 验证 /api/provide/tvbox 返回的 sites[].api 保留 :8443 端口
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/api/provide/tvbox", nil)
	c2.Request.RemoteAddr = "127.0.0.1:12345"
	c2.Request.Host = "eco.example.test"
	c2.Request.Header.Set("X-Forwarded-Proto", "https")
	ProvideHd.HandleProvideConfig(c2)
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", w2.Code, w2.Body.String())
	}
	var payload struct {
		Sites []struct {
			API string `json:"api"`
		} `json:"sites"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal tvbox config: %v", err)
	}
	if len(payload.Sites) == 0 || payload.Sites[0].API != "https://eco.example.test:8443/api/provide/vod" {
		t.Fatalf("expected sites[0].api to keep :8443, got %+v", payload.Sites)
	}

	// 验证 /api/provide/app 同样优先使用 SiteURL 的 :8443
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodGet, "/api/provide/app", nil)
	c3.Request.RemoteAddr = "127.0.0.1:12345"
	c3.Request.Host = "eco.example.test"
	c3.Request.Header.Set("X-Forwarded-Proto", "https")
	ProvideHd.HandleProvideApp(c3)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for /app, got %d body=%s", w3.Code, w3.Body.String())
	}
	var appPayload struct {
		Data struct {
			SiteURL string `json:"site_url"`
			LiveURL string `json:"live_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w3.Body.Bytes(), &appPayload); err != nil {
		t.Fatalf("unmarshal app config: %v", err)
	}
	if appPayload.Data.SiteURL != "https://eco.example.test:8443" || appPayload.Data.LiveURL != "https://eco.example.test:8443/api/provide/live" {
		t.Fatalf("expected app config to keep :8443, got %+v", appPayload.Data)
	}

	// 数据库不可用且请求缺 Host 时，不得把底层数据库错误覆盖成域名解析错误
	prevDB := db.Mdb
	db.Mdb = nil
	t.Cleanup(func() { db.Mdb = prevDB })
	_ = repobase.DropConfigCache(config.SiteConfigBasic)

	w4 := httptest.NewRecorder()
	c4, _ := gin.CreateTestContext(w4)
	c4.Request = httptest.NewRequest(http.MethodGet, "/api/provide/tvbox", nil)
	c4.Request.Host = ""
	ProvideHd.HandleProvideConfig(c4)
	if w4.Code != http.StatusInternalServerError || !strings.Contains(w4.Body.String(), "数据库未连接") {
		t.Fatalf("expected underlying DB error preserved, got status=%d body=%s", w4.Code, w4.Body.String())
	}
}
