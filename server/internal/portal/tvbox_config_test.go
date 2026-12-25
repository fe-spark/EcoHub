package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"server/internal/config"
	"server/internal/live"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/sourcecatalog"
)

func TestProvideService_GetTVBoxConfig_PerPrimarySourceIsolation(t *testing.T) {
	gdb := setupFilmServiceTestDB(t)
	if err := gdb.AutoMigrate(&model.TVBoxConfigRecord{}, &model.PrimaryState{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	if err := gdb.Create(&[]model.FilmSource{
		{Id: "src_a", Name: "甲站", Uri: "https://a.example/api.php/provide/vod", State: true, Sort: 0, Format: model.SourceFormatJSON},
		{Id: "src_b", Name: "乙站", Uri: "https://b.example/api.php/provide/vod", State: true, Sort: 1, Format: model.SourceFormatXML},
		{Id: "src_off", Name: "停用站", Uri: "https://off.example/api", State: false, Sort: 2},
	}).Error; err != nil {
		t.Fatalf("sources: %v", err)
	}
	sourcecatalog.InvalidateCollectSourceCatalog()
	sourcecatalog.InvalidatePrimarySourceCache()
	t.Cleanup(sourcecatalog.InvalidatePrimarySourceCache)

	if err := repobase.SaveSiteBasic(model.BasicConfig{SiteName: "我的影视库"}); err != nil {
		t.Fatalf("SaveSiteBasic: %v", err)
	}

	// 为主站 src_a 保存配置
	if err := sourcecatalog.SetPrimarySourceID("src_a"); err != nil {
		t.Fatalf("SetPrimarySourceID src_a: %v", err)
	}
	if err := repobase.SaveTVBoxConfig("src_a", model.TVBoxConfig{
		DirectSourceIDs: []string{"src_b", "src_off"},
		CustomDirectSites: []model.TVBoxDirectSite{
			{Name: "甲站自定义直连", Type: 1, API: "https://custom-a.example/vod", Searchable: true, Enabled: true},
			{Name: "禁用直连", Type: 1, API: "https://disabled.example/vod", Searchable: true, Enabled: false},
		},
	}); err != nil {
		t.Fatalf("SaveTVBoxConfig src_a: %v", err)
	}

	// 为主站 src_b 保存独立配置
	if err := repobase.SaveTVBoxConfig("src_b", model.TVBoxConfig{
		FilterSources:   true,
		DirectSourceIDs: []string{"src_a"},
		CustomDirectSites: []model.TVBoxDirectSite{
			{Name: "乙站自定义直连", Type: 0, API: "https://custom-b.example/vod", Searchable: true, Enabled: true},
		},
	}); err != nil {
		t.Fatalf("SaveTVBoxConfig src_b: %v", err)
	}

	// 1. 当前主站 src_a：应返回 src_a 的配置
	resA, err := ProvideSvc.buildTVBoxConfig("https://hub.example/", "", model.SubscriptionLegacy)
	if err != nil {
		t.Fatalf("GetTVBoxConfig A: %v", err)
	}
	sitesA, _ := resA["sites"].([]map[string]any)
	if len(sitesA) != 3 {
		t.Fatalf("期望 src_a 返回 3 个站点，实际 %d: %+v", len(sitesA), sitesA)
	}
	if sitesA[0]["name"] != "我的影视库" || sitesA[0]["key"] != "source_src_a" {
		t.Fatalf("src_a 主站异常: %+v", sitesA[0])
	}
	if sitesA[1]["key"] != "direct_src_b" || sitesA[1]["type"] != 0 {
		t.Fatalf("src_a 直连采集站异常: %+v", sitesA[1])
	}
	if sitesA[2]["key"] != "custom_1" || sitesA[2]["name"] != "甲站自定义直连" {
		t.Fatalf("src_a 自定义直连源异常: %+v", sitesA[2])
	}

	// 2. 切换主站到 src_b：应自动切到 src_b 的独立配置
	if err := sourcecatalog.SetPrimarySourceID("src_b"); err != nil {
		t.Fatalf("SetPrimarySourceID src_b: %v", err)
	}
	resB, err := ProvideSvc.buildTVBoxConfig("https://hub.example/", "", model.SubscriptionLegacy)
	if err != nil {
		t.Fatalf("GetTVBoxConfig B: %v", err)
	}
	sitesB, _ := resB["sites"].([]map[string]any)
	if len(sitesB) != 3 {
		t.Fatalf("期望 src_b 返回 3 个站点，实际 %d: %+v", len(sitesB), sitesB)
	}
	if sitesB[0]["key"] != "source_src_b" {
		t.Fatalf("src_b 主站异常: %+v", sitesB[0])
	}
	if sitesB[1]["key"] != "direct_src_a" || sitesB[1]["type"] != 1 {
		t.Fatalf("src_b 直连采集站异常: %+v", sitesB[1])
	}
	if sitesB[2]["name"] != "乙站自定义直连" {
		t.Fatalf("src_b 自定义直连源异常: %+v", sitesB[2])
	}

	// 3. 切回主站 src_a：原配置完整保留未覆盖
	if err := sourcecatalog.SetPrimarySourceID("src_a"); err != nil {
		t.Fatalf("SetPrimarySourceID src_a back: %v", err)
	}
	resABack, err := ProvideSvc.buildTVBoxConfig("https://hub.example/", "", model.SubscriptionLegacy)
	if err != nil {
		t.Fatalf("GetTVBoxConfig A back: %v", err)
	}
	sitesABack, _ := resABack["sites"].([]map[string]any)
	if len(sitesABack) != 3 || sitesABack[2]["name"] != "甲站自定义直连" {
		t.Fatalf("切回 src_a 后配置未保留: %+v", sitesABack)
	}
}

func TestFormatProvidePlayListsWithConfig_FilterSources(t *testing.T) {
	sources := []model.PlayLinkVo{
		{
			SourceId: "src_a",
			Name:     "甲站(主站)",
			LinkList: []model.MovieUrlInfo{{Episode: "第1集", Link: "https://a.com/1.m3u8"}},
		},
		{
			SourceId: "src_b",
			Name:     "乙站",
			LinkList: []model.MovieUrlInfo{{Episode: "第1集", Link: "https://b.com/1.m3u8"}},
		},
		{
			SourceId: "src_c",
			Name:     "丙站",
			LinkList: []model.MovieUrlInfo{{Episode: "第1集", Link: "https://c.com/1.m3u8"}},
		},
		{
			SourceId: "manual",
			IsManual: true,
			Name:     "自建源",
			LinkList: []model.MovieUrlInfo{{Episode: "正片", Link: "https://m.com/1.m3u8"}},
		},
	}

	// 开启白名单且仅勾选 src_b，当前主站 src_a 仍强制保留，manual 按 IncludeManual=true 置顶保留
	from, _ := formatProvidePlayListsWithConfig(sources, "src_a", model.TVBoxConfig{
		FilterSources:    true,
		AllowedSourceIDs: []string{"src_b"},
		IncludeManual:    true,
	})
	parts := strings.Split(from, "$$$")
	if len(parts) != 3 || parts[0] != "自建源" || parts[1] != "甲站(主站)" || parts[2] != "乙站" {
		t.Fatalf("期望 [自建源 甲站(主站) 乙站], 实际 %v", parts)
	}

	// 白名单为空且不保留 manual 时，仍保留当前主站 src_a
	fromPrimaryOnly, _ := formatProvidePlayListsWithConfig(sources, "src_a", model.TVBoxConfig{
		FilterSources:    true,
		AllowedSourceIDs: []string{},
		IncludeManual:    false,
	})
	if fromPrimaryOnly != "甲站(主站)" {
		t.Fatalf("期望仅保留主站 甲站(主站), 实际 %q", fromPrimaryOnly)
	}
}

func TestSaveTVBoxConfig_ValidateCustomDirectSites(t *testing.T) {
	gdb := setupFilmServiceTestDB(t)
	if err := gdb.AutoMigrate(&model.TVBoxConfigRecord{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	if err := repobase.SaveTVBoxConfig("", model.TVBoxConfig{}); err == nil {
		t.Fatalf("未传 sourceID 时应拒绝保存")
	}
	err := repobase.SaveTVBoxConfig("src_a", model.TVBoxConfig{
		CustomDirectSites: []model.TVBoxDirectSite{
			{Name: "缺少地址", Type: 1, API: ""},
		},
	})
	if err == nil {
		t.Fatalf("缺少接口地址时应返回校验错误")
	}
}

func TestGetTVBoxConfigForProvide_PropagatesCorruptedPayloadError(t *testing.T) {
	gdb := setupFilmServiceTestDB(t)
	if err := gdb.AutoMigrate(&model.TVBoxConfigRecord{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	if err := gdb.Create(&model.TVBoxConfigRecord{SourceId: "src_a", Payload: "{corrupted-json"}).Error; err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := repobase.GetTVBoxConfigForProvide("src_a"); err == nil {
		t.Fatalf("配置损坏时不应静默降级为默认全量配置")
	}
}

func TestFilmPlayInfo_AppliesSourceFilterConfig(t *testing.T) {
	gdb, mr := setupTestDBAndRedis(t)
	if err := gdb.Create(&[]model.FilmSource{
		{Id: "src_a", Name: "主站A", Uri: "https://a.example/api", State: true, Sort: 0},
		{Id: "src_b", Name: "附加B", Uri: "https://b.example/api", State: true, Sort: 1},
		{Id: "src_c", Name: "附加C", Uri: "https://c.example/api", State: true, Sort: 2},
	}).Error; err != nil {
		t.Fatalf("sources: %v", err)
	}
	sourcecatalog.InvalidateCollectSourceCatalog()
	sourcecatalog.InvalidatePrimarySourceCache()
	t.Cleanup(sourcecatalog.InvalidatePrimarySourceCache)
	if err := sourcecatalog.SetPrimarySourceID("src_a"); err != nil {
		t.Fatalf("SetPrimarySourceID: %v", err)
	}

	vo := model.MovieDetailVo{
		MovieDetail: model.MovieDetail{Id: 801, Name: "App过滤测试片"},
		List: []model.PlayLinkVo{
			{Id: "p1", SourceId: "src_a", Name: "主站A", LinkList: []model.MovieUrlInfo{{Episode: "正片", Link: "https://a.com/1.m3u8"}}},
			{Id: "p2", SourceId: "src_b", Name: "附加B", LinkList: []model.MovieUrlInfo{{Episode: "正片", Link: "https://b.com/1.m3u8"}}},
			{Id: "p3", SourceId: "src_c", Name: "附加C", LinkList: []model.MovieUrlInfo{{Episode: "正片", Link: "https://c.com/1.m3u8"}}},
			{Id: "pm", SourceId: "manual", IsManual: true, Name: "自建源", LinkList: []model.MovieUrlInfo{{Episode: "正片", Link: "https://m.com/1.m3u8"}}},
		},
	}
	raw, _ := json.Marshal(vo)
	if err := mr.Set(fmt.Sprintf("%s:%d", config.FilmPlayInfoKey, 801), string(raw)); err != nil {
		t.Fatalf("mr.Set: %v", err)
	}

	if err := repobase.SaveTVBoxConfig("src_a", model.TVBoxConfig{
		FilterSources:    true,
		AllowedSourceIDs: []string{"src_b"},
		IncludeManual:    false,
	}); err != nil {
		t.Fatalf("SaveTVBoxConfig: %v", err)
	}

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/api/films/play-info?id=801", nil)
	IndexHd.FilmPlayInfo(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Detail struct {
				List []model.PlayLinkVo `json:"list"`
			} `json:"detail"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Code != 0 {
		t.Fatalf("resp.Code = %d body=%s", resp.Code, w.Body.String())
	}
	got := make([]string, 0, len(resp.Data.Detail.List))
	for _, s := range resp.Data.Detail.List {
		got = append(got, s.SourceId)
	}
	if len(got) != 2 || got[0] != "src_a" || got[1] != "src_b" {
		t.Fatalf("期望 /api/films/play-info 仅返回 [src_a src_b], 实际 %v", got)
	}
}

func TestProvideService_GetTVBoxConfig_InjectsLivesWhenEnabled(t *testing.T) {
	gdb, _ := setupTestDBAndRedis(t)
	if err := gdb.AutoMigrate(&model.TVBoxConfigRecord{}, &model.PrimaryState{}, &model.LiveSource{}, &model.LiveChannel{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	if err := repobase.SaveSiteBasic(model.BasicConfig{SiteName: "测试站"}); err != nil {
		t.Fatalf("SaveSiteBasic: %v", err)
	}

	// 无直播源时不下发 lives
	cfgWithoutLive, err := ProvideSvc.buildTVBoxConfig("https://hub.example", "secret123", model.SubscriptionLegacy)
	if err != nil {
		t.Fatalf("GetTVBoxConfig without live: %v", err)
	}
	if _, exists := cfgWithoutLive["lives"]; exists {
		t.Fatalf("未配置直播源时不应下发 lives 字段")
	}

	// 添加启用直播源与频道后自动注入标准 lives
	src := model.LiveSource{ManagedKey: model.LiveManagedKeyIPTVApi, Name: "IPTV-API", Kind: model.LiveSourceKindM3U, Enabled: true}
	if err := gdb.Create(&src).Error; err != nil {
		t.Fatalf("create LiveSource failed: %v", err)
	}
	if err := gdb.Create(&model.LiveChannel{SourceID: src.ID, GroupName: "卫视频道", Name: "湖南卫视", NormName: "湖南卫视", StreamURL: "https://live.example/hn1.m3u8", Enabled: true}).Error; err != nil {
		t.Fatalf("create LiveChannel failed: %v", err)
	}
	live.DropLiveCache()
	if err := repobase.SaveSiteBasic(model.BasicConfig{
		SiteName:      "测试站",
		PrivateAccess: true,
	}); err != nil {
		t.Fatalf("SaveSiteBasic: %v", err)
	}

	cfgWithLive, err := ProvideSvc.buildTVBoxConfig("https://hub.example", "secret123", model.SubscriptionLegacy)
	if err != nil {
		t.Fatalf("GetTVBoxConfig with live: %v", err)
	}
	lives, ok := cfgWithLive["lives"].([]map[string]any)
	if !ok || len(lives) != 1 {
		t.Fatalf("期望注入 1 条 v2 lives 配置, 实际: %#v", cfgWithLive["lives"])
	}
	wantURL := "https://hub.example/api/provide/live?format=m3u&key=secret123"
	if lives[0]["name"] != "直播" || lives[0]["type"] != 0 || lives[0]["url"] != wantURL {
		t.Fatalf("unexpected v2 lives config: got=%#v wantURL=%s", lives[0], wantURL)
	}
	if _, hasEpg := lives[0]["epg"]; hasEpg {
		t.Fatalf("无 EPG 数据时不应下发 epg 字段: %#v", lives[0])
	}
	livesWithEpg := buildTVBoxLives("https://hub.example", "secret123", true)
	wantEPG := "https://hub.example/api/provide/live/epg/diyp?ch={name}&date={date}&key=secret123"
	if livesWithEpg[0]["epg"] != wantEPG {
		t.Fatalf("有 EPG 数据时应下发 DIYP epg: got=%#v wantEPG=%s", livesWithEpg[0], wantEPG)
	}
}
