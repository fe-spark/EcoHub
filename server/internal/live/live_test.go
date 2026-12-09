package live

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/mediaproxy"
	"server/internal/model"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupLiveTestEnv(t *testing.T) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis run: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	prevRdb := db.Rdb
	db.Rdb = rdb

	dsn := fmt.Sprintf("file:live_%d?mode=memory&cache=shared&_busy_timeout=5000", time.Now().UnixNano())
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("sqlite open: %v", err)
	}
	if err := gdb.AutoMigrate(&model.LiveSource{}, &model.LiveChannel{}, &model.SiteConfigRecord{}, &model.ProxyConfigRecord{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	prevMdb := db.Mdb
	db.Mdb = gdb

	t.Cleanup(func() {
		db.Rdb = prevRdb
		db.Mdb = prevMdb
		_ = rdb.Close()
		mr.Close()
	})
}

func TestNormalizeChannelName(t *testing.T) {
	cases := map[string]string{
		"CCTV-1":       "CCTV1",
		"CCTV 1 综合":    "CCTV1综合",
		"CCTV-5+ HD":   "CCTV5+",
		"湖南卫视 (HD)":    "湖南卫视",
		"浙江卫视 [1080P]": "浙江卫视",
		"江苏卫视 超清":      "江苏卫视",
	}
	for input, want := range cases {
		if got := NormalizeChannelName(input); got != want {
			t.Fatalf("NormalizeChannelName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestParsePlaylist_M3UAndTXT(t *testing.T) {
	m3uRaw := `#EXTM3U
#EXTINF:-1 tvg-id="CCTV1" tvg-name="CCTV-1" tvg-logo="https://img.example/cctv1.png" group-title="央视频道",CCTV-1 综合
https://stream.example/cctv1/index.m3u8
#EXTINF:-1 group-title="卫视频道",湖南卫视 HD
http://stream.example/hunan/live.m3u8
#EXTINF:-1 group-title="非法",非法协议
javascript:alert(1)
`
	m3uItems := ParsePlaylist(m3uRaw, model.LiveSourceKindM3U)
	if len(m3uItems) != 2 {
		t.Fatalf("expected 2 valid M3U items, got %d", len(m3uItems))
	}
	if m3uItems[0].GroupName != "央视频道" || m3uItems[0].TvgID != "CCTV1" || m3uItems[0].Logo != "https://img.example/cctv1.png" {
		t.Fatalf("unexpected first M3U item: %+v", m3uItems[0])
	}
	if m3uItems[1].NormName != "湖南卫视" {
		t.Fatalf("expected normalized name 湖南卫视, got %q", m3uItems[1].NormName)
	}

	txtRaw := `卫视频道,#genre#
湖南卫视,https://a.example/hn.m3u8#https://b.example/hn.m3u8$备用
浙江卫视,https://a.example/zj.m3u8
`
	txtItems := ParsePlaylist(txtRaw, model.LiveSourceKindTXT)
	if len(txtItems) != 3 {
		t.Fatalf("expected 3 TXT items, got %d", len(txtItems))
	}
	if txtItems[0].GroupName != "卫视频道" || txtItems[1].StreamURL != "https://b.example/hn.m3u8" {
		t.Fatalf("unexpected TXT items: %+v", txtItems)
	}
}

func TestLiveService_SaveAggregateAndProvide(t *testing.T) {
	setupLiveTestEnv(t)

	// 1. 手动源（源 A）
	srcA, warnA, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name:    "备用手动源",
		Kind:    model.LiveSourceKindManual,
		Content: "卫视频道,#genre#\n湖南卫视,https://manual.example/hn.m3u8\n东方卫视,https://manual.example/df.m3u8",
		Enabled: true,
		Sort:    10,
	})
	if err != nil || warnA != "" {
		t.Fatalf("SaveSource manual failed: err=%v warn=%s", err, warnA)
	}
	if srcA.ChannelCount != 2 {
		t.Fatalf("expected 2 channels, got %d", srcA.ChannelCount)
	}
	if _, manualSyncErr := LiveSvc.SyncSource(srcA.ID); manualSyncErr == nil {
		t.Fatalf("expected manual source SyncSource to be rejected")
	}

	// 非 http/https 协议阻断测试
	if _, _, badErr := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name:    "非法协议测试",
		Kind:    model.LiveSourceKindM3U,
		URI:     "ftp://example.com/live.m3u",
		Enabled: true,
	}); badErr == nil {
		t.Fatalf("expected non-http URI to be rejected")
	}

	// 全局代理未开启时禁止开启出站代理
	if _, _, proxyErr := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name:     "未开全局代理测试",
		Kind:     model.LiveSourceKindM3U,
		URI:      "https://example.com/live.m3u",
		UseProxy: true,
		Enabled:  true,
	}); proxyErr == nil {
		t.Fatalf("expected error when UseProxy=true without global proxy enabled")
	}

	// 2. 远端 M3U 源（源 B，优先级更高，使用 httptest 验证真实拉取与解析）
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1 group-title=\"卫视频道\" tvg-logo=\"https://logo.example/hn.png\",湖南卫视 HD\nhttps://primary.example/hn.m3u8\n"))
	}))
	defer srv.Close()

	srcB, warnB, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name:    "主订阅源",
		Kind:    model.LiveSourceKindM3U,
		URI:     srv.URL + "/live.m3u",
		Enabled: true,
		Sort:    1,
	})
	if err != nil || warnB != "" {
		t.Fatalf("SaveSource remote failed: err=%v warn=%s", err, warnB)
	}
	if srcB.ID == 0 || srcB.ChannelCount != 1 {
		t.Fatalf("expected synced remote source with 1 channel, got %+v", srcB)
	}

	payload, err := LiveSvc.GetPublicChannels()
	if err != nil {
		t.Fatalf("GetPublicChannels: %v", err)
	}
	if len(payload.Channels) != 2 {
		t.Fatalf("expected 2 merged channels (湖南卫视 + 东方卫视), got %d", len(payload.Channels))
	}
	if payload.Channels[0].Name != "湖南卫视 HD" || len(payload.Channels[0].Streams) != 2 {
		t.Fatalf("expected 湖南卫视 with 2 streams, got %+v", payload.Channels[0])
	}
	if payload.Channels[0].Streams[0].URL != "https://primary.example/hn.m3u8" {
		t.Fatalf("expected sort=1 source stream first, got %+v", payload.Channels[0].Streams)
	}

	// 验证 Redis 缓存已写入
	if cached, err := db.Rdb.Get(db.Cxt, config.LiveChannelsCacheKey).Result(); err != nil || cached == "" {
		t.Fatalf("expected live cache populated, err=%v", err)
	}

	// 验证订阅输出
	txtOut, err := LiveSvc.BuildProvideLiveText("txt")
	if err != nil || !strings.Contains(txtOut, "卫视频道,#genre#") || !strings.Contains(txtOut, "https://primary.example/hn.m3u8") {
		t.Fatalf("unexpected txt output: err=%v out=%s", err, txtOut)
	}
	m3uOut, err := LiveSvc.BuildProvideLiveText("m3u")
	if err != nil || !strings.Contains(m3uOut, "#EXTM3U") || !strings.Contains(m3uOut, "logo.example/hn.png") {
		t.Fatalf("unexpected m3u output: err=%v out=%s", err, m3uOut)
	}

	// 停用源 A 后仅剩 1 个频道
	if err := LiveSvc.SetSourceState(srcA.ID, false); err != nil {
		t.Fatalf("SetSourceState: %v", err)
	}
	payloadAfterDisable, err := LiveSvc.GetPublicChannels()
	if err != nil {
		t.Fatalf("GetPublicChannels after disable: %v", err)
	}
	if len(payloadAfterDisable.Channels) != 1 || len(payloadAfterDisable.Channels[0].Streams) != 1 {
		t.Fatalf("expected 1 channel with 1 stream after disable, got %+v", payloadAfterDisable.Channels)
	}
}

func TestLiveService_TruncatesOverlongFieldsAndPaginates(t *testing.T) {
	setupLiveTestEnv(t)

	longGroup := strings.Repeat("分", 80)
	longName := strings.Repeat("台", 150)
	longTvgID := strings.Repeat("X", 150)
	content := strings.Join([]string{
		longGroup + ",#genre#",
		longName + ",https://a.example/long.m3u8",
		"CCTV1,https://a.example/cctv1.m3u8",
		"湖南卫视,https://a.example/hn.m3u8",
	}, "\n")

	src, warn, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name:    "长字段测试源",
		Kind:    model.LiveSourceKindManual,
		Content: content,
		Enabled: true,
		Sort:    1,
	})
	if err != nil || warn != "" {
		t.Fatalf("SaveSource failed: err=%v warn=%s", err, warn)
	}
	if src.ChannelCount != 3 {
		t.Fatalf("expected 3 channels, got %d", src.ChannelCount)
	}

	var ch model.LiveChannel
	if err := db.Mdb.Where("source_id = ?", src.ID).Order("sort asc").First(&ch).Error; err != nil {
		t.Fatalf("query channel: %v", err)
	}
	if len([]rune(ch.GroupName)) != 64 || len([]rune(ch.Name)) != 128 || len([]rune(ch.NormName)) != 128 {
		t.Fatalf("expected truncated rune lengths (64/128/128), got group=%d name=%d norm=%d",
			len([]rune(ch.GroupName)), len([]rune(ch.Name)), len([]rune(ch.NormName)))
	}

	// 验证分页与筛选
	page1, err := LiveSvc.GetPublicChannelsPage("", "", 1, 2, false)
	if err != nil {
		t.Fatalf("GetPublicChannelsPage p1: %v", err)
	}
	if page1.Total != 3 || page1.TotalChannels != 3 || len(page1.Channels) != 2 || !page1.HasMore {
		t.Fatalf("unexpected page1: %+v", page1)
	}
	page2, err := LiveSvc.GetPublicChannelsPage("", "", 2, 2, false)
	if err != nil {
		t.Fatalf("GetPublicChannelsPage p2: %v", err)
	}
	if len(page2.Channels) != 1 || page2.HasMore {
		t.Fatalf("unexpected page2: %+v", page2)
	}
	filtered, err := LiveSvc.GetPublicChannelsPage("", "cctv", 1, 10, false)
	if err != nil {
		t.Fatalf("GetPublicChannelsPage filter: %v", err)
	}
	if filtered.Total != 1 || filtered.TotalChannels != 3 || filtered.Channels[0].Name != "CCTV1" {
		t.Fatalf("unexpected filtered page: %+v", filtered)
	}

	// 验证 M3U tvg-id 截断
	m3uSrc, m3uWarn, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name:    "超长TvgID源",
		Kind:    model.LiveSourceKindManual,
		Content: fmt.Sprintf("#EXTM3U\n#EXTINF:-1 tvg-id=%q group-title=%q,%s\nhttps://a.example/m3u.m3u8\n", longTvgID, longGroup, longName),
		Enabled: true,
		Sort:    2,
	})
	if err != nil || m3uWarn != "" {
		t.Fatalf("SaveSource m3u failed: err=%v warn=%s", err, m3uWarn)
	}
	var m3uCh model.LiveChannel
	if err := db.Mdb.Where("source_id = ?", m3uSrc.ID).First(&m3uCh).Error; err != nil {
		t.Fatalf("query m3u channel: %v", err)
	}
	if len([]rune(m3uCh.TvgID)) != 128 {
		t.Fatalf("expected tvgId truncated to 128 runes, got %d", len([]rune(m3uCh.TvgID)))
	}
}

func TestLiveService_CacheDropPreventsStaleWriteback(t *testing.T) {
	setupLiveTestEnv(t)

	src, _, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name:    "待删源",
		Kind:    model.LiveSourceKindManual,
		Content: "央视频道,#genre#\nCCTV1,https://a.example/cctv1.m3u8",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("SaveSource: %v", err)
	}
	stalePayload, err := LiveSvc.GetPublicChannels()
	if err != nil {
		t.Fatalf("GetPublicChannels: %v", err)
	}

	verBefore := liveCacheVer.Load()
	if err := LiveSvc.DeleteSource(src.ID); err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}

	// 模拟构建期跨越 DeleteSource + DropLiveCache 的写回竞态，必须被版本号拦截
	if !storeLiveCacheIfCurrent(verBefore, stalePayload) {
		t.Fatalf("expected stale writeback after DropLiveCache to be rejected")
	}
	if exists, err := db.Rdb.Exists(db.Cxt, config.LiveChannelsCacheKey).Result(); err != nil || exists != 0 {
		t.Fatalf("expected redis cache key to stay deleted, exists=%d err=%v", exists, err)
	}
	if LiveSvc.HasEnabledChannels() {
		t.Fatalf("expected HasEnabledChannels=false after deleting only source")
	}
}

func TestLiveService_ParserEdgeCasesTXTSanitizeCursorAndMediaProxy(t *testing.T) {
	setupLiveTestEnv(t)
	mediaproxy.UpdateMediaProxyRuntime(model.MediaProxyConfig{Enabled: false}, "https://hub.example")
	t.Cleanup(func() {
		mediaproxy.InvalidateMediaProxyMemoryCache()
	})

	// 1. M3U 保留 URL 中的 $，允许频道名含逗号；TXT 支持 #GENRE# 与带空格的 , #genre#
	parsedM3U := ParsePlaylist(
		"#EXTM3U\n#EXTINF:-1 tvg-logo=\"https://img.example/bbc.png\" group-title=\"新闻, 资讯\",BBC, News\nhttps://cdn.example/live.m3u8?auth=a$b\n",
		model.LiveSourceKindM3U,
	)
	if len(parsedM3U) != 1 || parsedM3U[0].StreamURL != "https://cdn.example/live.m3u8?auth=a$b" {
		t.Fatalf("M3U 不应截断 URL 中的 $: %+v", parsedM3U)
	}

	parsedTXT := ParsePlaylist(
		"央视频道, #GENRE#\nCCTV1,https://a.example/a$b/live.m3u8$高清\n",
		model.LiveSourceKindTXT,
	)
	if len(parsedTXT) != 1 || parsedTXT[0].GroupName != "央视频道" || parsedTXT[0].StreamURL != "https://a.example/a$b/live.m3u8" {
		t.Fatalf("TXT 解析 #GENRE# 或 $ 后缀异常: %+v", parsedTXT)
	}

	// 2. 写入含逗号频道名的 M3U 记录 + 超 500 条频道验证游标跨批读取不漏不重
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	b.WriteString("#EXTINF:-1 tvg-logo=\"https://img.example/bbc.png\" group-title=\"新闻, 资讯\",BBC, News\n")
	b.WriteString("https://cdn.example/live.m3u8?auth=a$b\n")
	for i := 1; i <= 540; i++ {
		fmt.Fprintf(&b, "#EXTINF:-1 group-title=\"测试组\",频道%d\nhttps://cdn.example/ch/%d.m3u8\n", i, i)
	}

	src, warn, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name:    "大批量手动源",
		Kind:    model.LiveSourceKindManual,
		Content: b.String(),
		Enabled: true,
		Sort:    1,
	})
	if err != nil || warn != "" {
		t.Fatalf("SaveSource failed: err=%v warn=%s", err, warn)
	}
	if src.ChannelCount != 541 {
		t.Fatalf("expected 541 channels, got %d", src.ChannelCount)
	}

	page1, err := LiveSvc.GetPublicChannelsPage("", "", 1, 10, false)
	if err != nil {
		t.Fatalf("GetPublicChannelsPage: %v", err)
	}
	if page1.TotalChannels != 541 {
		t.Fatalf("expected TotalChannels=541 across cursor batches, got %d", page1.TotalChannels)
	}

	// 3. TXT 导出必须清洗分组与频道名中的逗号，避免断行/断链
	txtOut, err := LiveSvc.BuildProvideLiveText("txt")
	if err != nil {
		t.Fatalf("BuildProvideLiveText txt: %v", err)
	}
	if !strings.Contains(txtOut, "新闻， 资讯,#genre#\nBBC， News,https://cdn.example/live.m3u8?auth=a$b\n") {
		t.Fatalf("TXT 输出未正确替换逗号: %s", txtOut[:min(len(txtOut), 300)])
	}

	// 4. 开启媒体反代后，无需清直播缓存即可在分页与 M3U 导出中动态生效
	mediaproxy.UpdateMediaProxyRuntime(model.MediaProxyConfig{
		Enabled:  true,
		Template: "https://cdn-proxy.example/img?url={url}",
	}, "https://hub.example")
	pageWithProxy, err := LiveSvc.GetPublicChannelsPage("", "BBC", 1, 10, false)
	if err != nil || len(pageWithProxy.Channels) != 1 {
		t.Fatalf("GetPublicChannelsPage BBC: err=%v len=%d", err, len(pageWithProxy.Channels))
	}
	if !strings.HasPrefix(pageWithProxy.Channels[0].Logo, "https://cdn-proxy.example/img?url=") {
		t.Fatalf("expected dynamic wrapped logo after media proxy toggle, got %s", pageWithProxy.Channels[0].Logo)
	}
	m3uOut, err := LiveSvc.BuildProvideLiveText("m3u")
	if err != nil {
		t.Fatalf("BuildProvideLiveText m3u: %v", err)
	}
	if !strings.Contains(m3uOut, "https://cdn-proxy.example/img?url=") {
		t.Fatalf("expected M3U logo to use updated media proxy")
	}
}

func TestLiveService_SaveSourceEnabledToggle(t *testing.T) {
	setupLiveTestEnv(t)

	// 1. 新建时关闭启用开关（Enabled=false）必须保留为 false，不能被 gorm default:true 覆盖
	createdDisabled, warn, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name:    "新建停用源",
		Kind:    model.LiveSourceKindManual,
		Content: "央视频道,#genre#\nCCTV1,https://a.example/cctv1.m3u8",
		Enabled: false,
		Sort:    1,
	})
	if err != nil || warn != "" {
		t.Fatalf("SaveSource create disabled failed: err=%v warn=%s", err, warn)
	}
	var reloaded model.LiveSource
	if err := db.Mdb.First(&reloaded, createdDisabled.ID).Error; err != nil {
		t.Fatalf("reload created source: %v", err)
	}
	if reloaded.Enabled {
		t.Fatalf("expected newly created disabled source to stay false in DB, got true")
	}

	// 2. 编辑时开启（false -> true）与再次关闭（true -> false）均须生效
	editedEnabled, warn, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		ID:      createdDisabled.ID,
		Name:    "新建停用源",
		Kind:    model.LiveSourceKindManual,
		Content: "央视频道,#genre#\nCCTV1,https://a.example/cctv1.m3u8",
		Enabled: true,
		Sort:    1,
	})
	if err != nil || warn != "" {
		t.Fatalf("SaveSource edit enable failed: err=%v warn=%s", err, warn)
	}
	if !editedEnabled.Enabled {
		t.Fatalf("expected edited source to be enabled")
	}

	editedDisabled, warn, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		ID:      createdDisabled.ID,
		Name:    "新建停用源",
		Kind:    model.LiveSourceKindManual,
		Content: "央视频道,#genre#\nCCTV1,https://a.example/cctv1.m3u8",
		Enabled: false,
		Sort:    1,
	})
	if err != nil || warn != "" {
		t.Fatalf("SaveSource edit disable failed: err=%v warn=%s", err, warn)
	}
	if err := db.Mdb.First(&reloaded, editedDisabled.ID).Error; err != nil {
		t.Fatalf("reload edited source: %v", err)
	}
	if reloaded.Enabled {
		t.Fatalf("expected edited disabled source to stay false in DB, got true")
	}
}

func TestLiveService_HTTPSOnlyFilteringPreservesProvide(t *testing.T) {
	setupLiveTestEnv(t)

	_, warn, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name: "混合协议源",
		Kind: model.LiveSourceKindManual,
		Content: strings.Join([]string{
			"央视,#genre#",
			"CCTV1,http://plain.example/cctv1.m3u8#https://tls.example/cctv1.m3u8",
			"CCTV11,http://plain.example/cctv11.m3u8",
			"地方,#genre#",
			"北京卫视,http://plain.example/btv.m3u8",
		}, "\n"),
		Enabled: true,
		Sort:    1,
	})
	if err != nil || warn != "" {
		t.Fatalf("SaveSource failed: err=%v warn=%s", err, warn)
	}

	// HTTP 部署环境不过滤：保留全部 3 个频道、2 个分组及 http:// 线路
	httpPage, err := LiveSvc.GetPublicChannelsPage("", "", 1, 10, false)
	if err != nil {
		t.Fatalf("GetPublicChannelsPage http: %v", err)
	}
	if httpPage.TotalChannels != 3 || len(httpPage.Groups) != 2 || len(httpPage.Channels[0].Streams) != 2 {
		t.Fatalf("expected unfiltered HTTP payload, got %+v", httpPage)
	}

	// HTTPS 部署环境自动过滤：仅保留 CCTV1 的 https 线路，纯 http 的 CCTV11 与空分组“地方”被移除
	httpsPage, err := LiveSvc.GetPublicChannelsPage("", "", 1, 10, true)
	if err != nil {
		t.Fatalf("GetPublicChannelsPage https: %v", err)
	}
	if httpsPage.TotalChannels != 1 || len(httpsPage.Channels) != 1 || len(httpsPage.Groups) != 1 {
		t.Fatalf("expected 1 filtered channel and 1 group, got %+v", httpsPage)
	}
	if httpsPage.Groups[0].Name != "央视" || httpsPage.Groups[0].Count != 1 {
		t.Fatalf("unexpected group stats after https filter: %+v", httpsPage.Groups)
	}
	if len(httpsPage.Channels[0].Streams) != 1 || httpsPage.Channels[0].Streams[0].URL != "https://tls.example/cctv1.m3u8" {
		t.Fatalf("expected only https stream left, got %+v", httpsPage.Channels[0].Streams)
	}

	// 订阅接口与底层缓存不受 HTTPS 过滤影响，TVBox 仍能拿到全部 http:// 与 https:// 线路
	m3uOut, err := LiveSvc.BuildProvideLiveText("m3u")
	if err != nil || !strings.Contains(m3uOut, "http://plain.example/cctv11.m3u8") || !strings.Contains(m3uOut, "http://plain.example/btv.m3u8") {
		t.Fatalf("expected provide M3U to retain all http streams, err=%v out=%s", err, m3uOut)
	}
}
