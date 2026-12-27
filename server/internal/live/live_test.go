package live

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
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
	DropLiveCache()
	DropEpgCache()

	t.Cleanup(func() {
		DropLiveCache()
		DropEpgCache()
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

func TestParsePlaylist_M3UAndPlaceholderGroup(t *testing.T) {
	raw := `#EXTM3U x-tvg-url="https://epg.example/a.xml, https://epg.example/b.xml.gz"
#EXTINF:-1 tvg-id="cctv1" tvg-name="CCTV-1" tvg-logo="https://img.example/1.png" group-title="Undefined",CCTV1 综合
https://stream.example/cctv1.m3u8
#EXTINF:-1 group-title="央视",CCTV2
javascript:alert(1)
`
	pl := ParsePlaylistEx(raw, model.LiveSourceKindM3U)
	if len(pl.EpgURLs) != 2 {
		t.Fatalf("unexpected EpgURLs: %+v", pl.EpgURLs)
	}
	if len(pl.Channels) != 1 || pl.Channels[0].GroupName != defaultLiveGroup || pl.Channels[0].TvgName != "CCTV-1" {
		t.Fatalf("unexpected parsed channels: %+v", pl.Channels)
	}
}

func TestIPTVApi_LifecycleEPGLogoAndBackup(t *testing.T) {
	setupLiveTestEnv(t)

	now := time.Now().In(epgLocSH)
	curStart := now.Add(-15 * time.Minute).Format(epgTimeLayout)
	curEnd := now.Add(45 * time.Minute).Format(epgTimeLayout)
	xmltv := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="ch1"><display-name>CCTV-1</display-name></channel>
  <programme start="%s" stop="%s" channel="ch1"><title>新闻联播</title></programme>
</tv>`, curStart, curEnd)
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	_, _ = gz.Write([]byte(xmltv))
	_ = gz.Close()

	var srvURL string
	var seenAuth string
	mux := http.NewServeMux()
	mux.HandleFunc("/m3u", func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		fmt.Fprintf(w, "#EXTM3U x-tvg-url=\"%s/epg.xml.gz\"\n", srvURL)
		fmt.Fprintf(w, "#EXTINF:-1 group-title=\"Undefined\",未分类频道\n%s/live/other.m3u8\n", srvURL)
		fmt.Fprintf(w, "#EXTINF:-1 tvg-id=\"ch1\" tvg-name=\"CCTV-1\" tvg-logo=\"%s/logo.png\" group-title=\"央视\",CCTV1\n%s/live/cctv1.m3u8\n", srvURL, srvURL)
	})
	mux.HandleFunc("/epg.xml.gz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(gzBuf.Bytes())
	})
	mux.HandleFunc("/logo.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	// 1. 连通性测试
	testRes, err := LiveSvc.TestIPTVApi(model.LiveIPTVApiConfig{
		BaseURL:         srv.URL,
		ListPath:        "/m3u",
		EpgPath:         "/epg.xml.gz",
		AuthToken:       "api-tok",
	})
	if err != nil || testRes.ChannelCount != 2 || !testRes.EpgAvailable {
		t.Fatalf("unexpected TestIPTVApi: res=%+v err=%v", testRes, err)
	}
	if seenAuth != "Bearer api-tok" {
		t.Fatalf("expected Bearer token, got %q", seenAuth)
	}

	// 2. 保存并启用，同步频道 + EPG + “其他”分组排末尾
	saved, warn, didSync, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
		Enabled:         true,
		BaseURL:         srv.URL,
		ListPath:        "/m3u",
		EpgPath:         "/epg.xml.gz",
		AuthToken:       "api-tok",
	})
	if err != nil || warn != "" || !didSync || !saved.Enabled || !saved.AuthTokenConfigured || saved.ChannelCount != 2 || saved.EpgCount != 1 {
		t.Fatalf("unexpected SaveIPTVApiConfig: saved=%+v didSync=%v warn=%q err=%v", saved, didSync, warn, err)
	}
	// 无有效改动再次保存时，不重复触发主动同步
	_, warn, didSyncAgain, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
		Enabled:         true,
		BaseURL:         srv.URL,
		ListPath:        "/m3u",
		EpgPath:         "/epg.xml.gz",
	})
	if err != nil || warn != "" || didSyncAgain {
		t.Fatalf("expected no sync when saving unchanged enabled config: didSync=%v warn=%q err=%v", didSyncAgain, warn, err)
	}

	if !LiveSvc.IsIPTVApiEnabled() {
		t.Fatalf("expected IsIPTVApiEnabled=true after enable")
	}
	pub, err := LiveSvc.GetPublicChannels()
	if err != nil || len(pub.Groups) != 2 || pub.Groups[0].Name != "央视" || pub.Groups[1].Name != defaultLiveGroup {
		t.Fatalf("expected 央视 then %s, got err=%v groups=%+v", defaultLiveGroup, err, pub.Groups)
	}
	if pub.Channels[0].Name != "CCTV1" || !strings.HasPrefix(pub.Channels[0].Logo, "/api/live/logo/") {
		t.Fatalf("expected CCTV1 with proxied logo first, got %+v", pub.Channels[0])
	}
	if nowMap := LiveSvc.GetEpgNow([]string{pub.Channels[0].Key}); nowMap[pub.Channels[0].Key].Current == nil {
		t.Fatalf("expected current EPG for CCTV1, got %+v", nowMap)
	}
	var m3uBuf, txtBuf bytes.Buffer
	if err := writeProvideLivePayload(&m3uBuf, pub, "m3u", "https://hub.example", "https://hub.example/api/provide/live/epg.xml", "k1"); err != nil {
		t.Fatalf("writeProvideLivePayload m3u: %v", err)
	}
	if err := writeProvideLivePayload(&txtBuf, pub, "txt", "", "", ""); err != nil {
		t.Fatalf("writeProvideLivePayload txt: %v", err)
	}

	// 3. 缓存与台标反代
	if exists, err := db.Rdb.Exists(db.Cxt, config.LiveChannelsCacheKey).Result(); err != nil || exists == 0 {
		t.Fatalf("expected redis live cache set, exists=%d err=%v", exists, err)
	}
	hash := strings.TrimPrefix(pub.Channels[0].Logo, "/api/live/logo/")
	invalidateProxiedLogos()
	if data, ct, err := LiveSvc.FetchProxiedLogo(hash); err != nil || len(data) == 0 || !strings.HasPrefix(ct, "image/") {
		t.Fatalf("FetchProxiedLogo after invalidate failed: err=%v ct=%q len=%d", err, ct, len(data))
	}

	// 4. 备份导出（不泄露 Token）与恢复
	exp, err := LiveSvc.ExportIPTVApiBackup()
	if err != nil || exp.AuthToken != "" || exp.BaseURL != srv.URL {
		t.Fatalf("unexpected ExportIPTVApiBackup: exp=%+v err=%v", exp, err)
	}
	if err := LiveSvc.ImportIPTVApiBackup(&exp); err != nil {
		t.Fatalf("ImportIPTVApiBackup: %v", err)
	}

	// 5. 关闭并清除 Token 与服务地址
	disabled, warn, didSyncDisable, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
		Enabled:         false,
		BaseURL:         "",
		ListPath:        "/m3u",
		ClearAuthToken:  true,
	})
	if err != nil || warn != "" || didSyncDisable || disabled.Enabled || disabled.AuthTokenConfigured || disabled.BaseURL != "" {
		t.Fatalf("unexpected disabled config: %+v didSync=%v warn=%q err=%v", disabled, didSyncDisable, warn, err)
	}
	if persisted, err := LiveSvc.GetIPTVApiConfig(); err != nil || persisted.BaseURL != "" {
		t.Fatalf("expected persisted baseUrl cleared, got %+v err=%v", persisted, err)
	}
	if err := db.Mdb.Create(&model.LiveSource{Name: "legacy-ghost", Kind: model.LiveSourceKindM3U, Enabled: true}).Error; err != nil {
		t.Fatalf("seed legacy ghost source: %v", err)
	}
	var ghost model.LiveSource
	db.Mdb.Where("name = ?", "legacy-ghost").First(&ghost)
	if err := db.Mdb.Create(&model.LiveChannel{SourceID: ghost.ID, GroupName: "幽灵", Name: "GhostTV", NormName: "GHOSTTV", StreamURL: "https://ghost.example/1.m3u8", Enabled: true}).Error; err != nil {
		t.Fatalf("seed legacy ghost channel: %v", err)
	}
	DropLiveCache()
	if LiveSvc.IsIPTVApiEnabled() || LiveSvc.HasEnabledChannels() {
		t.Fatalf("expected IsIPTVApiEnabled=false and HasEnabledChannels=false after disable even with legacy ghost source")
	}
	if pubAfter, err := LiveSvc.GetPublicChannels(); err != nil || len(pubAfter.Channels) != 0 {
		t.Fatalf("expected legacy ghost source ignored in public channels, err=%v got=%+v", err, pubAfter.Channels)
	}
}

func TestLogoProxy_SecurityHeadersAndPenetrationGuard(t *testing.T) {
	setupLiveTestEnv(t)

	mux := http.NewServeMux()
	mux.HandleFunc("/evil.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(`<svg onload="alert(1)"></svg>`))
	})
	mux.HandleFunc("/ok.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	svgHash := computeLogoHash(srv.URL + "/evil.svg")
	okHash := computeLogoHash(srv.URL + "/ok.png")
	resetProxiedLogosIfVersion(liveChannelsCache.version(), map[string]logoProxyEntry{
		svgHash: {targetURL: srv.URL + "/evil.svg"},
		okHash:  {targetURL: srv.URL + "/ok.png"},
	})
	if _, _, err := LiveSvc.FetchProxiedLogo(svgHash); err == nil {
		t.Fatalf("expected svg rejected")
	}

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/live/logo/"+okHash, nil)
	c.Params = gin.Params{{Key: "hash", Value: okHash}}
	LiveHd.ServeProxiedLogo(c)
	if w.Code != http.StatusOK || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected logo response: code=%d nosniff=%q", w.Code, w.Header().Get("X-Content-Type-Options"))
	}

	// 空库未知 hash 首次穿透重建后 logoProxyLoaded 必须置 true
	DropLiveCache()
	if _, _, err := LiveSvc.FetchProxiedLogo("nonexistent"); err == nil {
		t.Fatalf("expected error for unknown hash")
	}
	if _, _, loaded := lookupProxiedLogo("nonexistent"); !loaded {
		t.Fatalf("expected logoProxyLoaded=true after empty rebuild")
	}
}

func TestEpgNow_EmptyCapAndBinarySearch(t *testing.T) {
	setupLiveTestEnv(t)

	now := time.Now().Unix()
	byKey := make(map[string][]model.LiveEpgProgramVO, 250)
	keys := make([]string, 0, 250)
	for i := 0; i < 250; i++ {
		k := fmt.Sprintf("ch-%03d", i)
		keys = append(keys, k)
		byKey[k] = []model.LiveEpgProgramVO{
			{Title: "past", Start: now - 7200, End: now - 3600},
			{Title: "now", Start: now - 600, End: now + 600},
			{Title: "next", Start: now + 600, End: now + 3600},
		}
	}
	epgIndexCache.set("", &epgIndex{UpdatedAt: now, ByKey: byKey}, 0)

	if empty := LiveSvc.GetEpgNow(nil); len(empty) != 0 {
		t.Fatalf("expected empty map for nil keys, got %d", len(empty))
	}
	if got := LiveSvc.GetEpgNow([]string{"ch-000"})["ch-000"]; got.Current == nil || got.Current.Title != "now" || got.Next == nil || got.Next.Title != "next" {
		t.Fatalf("unexpected GetEpgNow result: %+v", got)
	}
	if capped := LiveSvc.GetEpgNow(keys); len(capped) != maxEpgNowKeys {
		t.Fatalf("expected capped to %d keys, got %d", maxEpgNowKeys, len(capped))
	}
	deduped := dedupeAndSortPrograms([]model.LiveEpgProgramVO{
		{Start: 1700000040, End: 1700001840, Title: "晚间新闻"},
		{Start: 1700000070, End: 1700001870, Title: "晚间新闻"}, // 同一分钟差 30 秒，应去重
		{Start: 1700001840, End: 1700002400, Title: "天气预报"},
	})
	if len(deduped) != 2 {
		t.Fatalf("expected 2 deduped programs, got %d: %+v", len(deduped), deduped)
	}
}

func TestSourceToken_SameOriginAndURLErrorRedacted(t *testing.T) {
	setupLiveTestEnv(t)

	if got := tokenForSameOrigin("http://a.local:8080/m3u", "http://b.local:8080/epg.xml", "tok"); got != "" {
		t.Fatalf("expected token stripped on cross-origin, got %q", got)
	}
	if got := tokenForSameOrigin("http://a.local:8080/m3u", "http://a.local:8080/epg.xml", "tok"); got != "tok" {
		t.Fatalf("expected token preserved on same-origin, got %q", got)
	}
	_, _, err := liveGETBytes("http://127.0.0.1:1/m3u?token=leak-me-not", 500*time.Millisecond, 1024, "")
	if err == nil || strings.Contains(err.Error(), "leak-me-not") {
		t.Fatalf("expected redacted error, got %v", err)
	}
}

func TestManageChannels_UpdateBatchAndSyncPreservesCustomized(t *testing.T) {
	setupLiveTestEnv(t)

	m3u := strings.Join([]string{
		"#EXTM3U",
		`#EXTINF:-1 tvg-id="c1" group-title="央视",CCTV-1`,
		"http://stream.local/cctv1.m3u8",
		`#EXTINF:-1 tvg-id="c2" group-title="卫视",湖南卫视`,
		"http://stream.local/hunan.m3u8",
	}, "\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(m3u))
	}))
	defer srv.Close()

	src := model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            model.LiveSourceKindM3U,
		URI:             srv.URL + "/m3u",
		Enabled:         true,
	}
	if err := db.Mdb.Create(&src).Error; err != nil {
		t.Fatalf("create source: %v", err)
	}
	if _, err := LiveSvc.syncSourceRecord(&src); err != nil {
		t.Fatalf("initial sync: %v", err)
	}

	page, err := LiveSvc.ListManageChannels("", "", "all", 1, 20)
	if err != nil || page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("unexpected list: total=%d len=%d err=%v", page.Total, len(page.Items), err)
	}

	// 手动维护第 1 条（修改名称/分组/排序/停用）
	targetID := page.Items[0].Streams[0].ID
	updated, err := LiveSvc.UpdateManageChannel(targetID, model.LiveChannelUpdateReq{
		Name:      "央视一套",
		GroupName: "精选",
		Logo:      "http://logo.local/c1.png",
		Sort:      99,
		Enabled:   false,
	})
	if err != nil || !updated.Customized || updated.Enabled || updated.Name != "央视一套" || updated.GroupName != "精选" {
		t.Fatalf("unexpected update: %+v err=%v", updated, err)
	}

	// 再次同步，上游改了 CCTV-1 的名称和分组，但应保留手动维护字段；新增第 3 条应为未维护状态
	m3u = strings.Join([]string{
		"#EXTM3U",
		`#EXTINF:-1 tvg-id="c1" group-title="央视新版",CCTV-1 HD`,
		"http://stream.local/cctv1.m3u8",
		`#EXTINF:-1 tvg-id="c2" group-title="卫视",湖南卫视`,
		"http://stream.local/hunan.m3u8",
		`#EXTINF:-1 tvg-id="c3" group-title="卫视",浙江卫视`,
		"http://stream.local/zhejiang.m3u8",
	}, "\n")
	if _, err := LiveSvc.syncSourceRecord(&src); err != nil {
		t.Fatalf("re-sync: %v", err)
	}

	after, err := LiveSvc.ListManageChannels("", "", "all", 1, 20)
	if err != nil || after.Total != 3 {
		t.Fatalf("unexpected after re-sync: total=%d err=%v", after.Total, err)
	}
	var c1, c3 *model.LiveChannel
	for i := range after.Items {
		for j := range after.Items[i].Streams {
			st := &after.Items[i].Streams[j]
			switch st.StreamURL {
			case "http://stream.local/cctv1.m3u8":
				c1 = st
			case "http://stream.local/zhejiang.m3u8":
				c3 = st
			}
		}
	}
	if c1 == nil || !c1.Customized || c1.Name != "央视一套" || c1.GroupName != "精选" || c1.Sort != 99 || c1.Enabled || c1.MergeKey != "央视一套" {
		t.Fatalf("expected customized fields and merge_key preserved on re-sync, got %+v", c1)
	}
	if c3 == nil || c3.Customized || !c3.Enabled || c3.Name != "浙江卫视" {
		t.Fatalf("expected new channel synced normally, got %+v", c3)
	}

	// 恢复默认：清除 customized 并立即从上游同步还原元数据（停用状态按 enabled=false 保留，仅还原原数据）
	affectedReset, syncWarn, err := LiveSvc.ResetChannelsCustomized(model.LiveChannelResetReq{
		IDs: []uint{c1.ID},
	})
	if err != nil || syncWarn != "" || affectedReset != 1 {
		t.Fatalf("ResetChannelsCustomized failed: affected=%d warn=%q err=%v", affectedReset, syncWarn, err)
	}
	afterReset, err := LiveSvc.ListManageChannels("", "", "all", 1, 20)
	if err != nil {
		t.Fatalf("list after reset: %v", err)
	}
	var restored *model.LiveChannel
	for i := range afterReset.Items {
		for j := range afterReset.Items[i].Streams {
			if afterReset.Items[i].Streams[j].StreamURL == "http://stream.local/cctv1.m3u8" {
				restored = &afterReset.Items[i].Streams[j]
			}
		}
	}
	if restored == nil || restored.Customized || restored.Enabled || restored.Name != "CCTV-1 HD" || restored.GroupName != "央视新版" {
		t.Fatalf("expected c1 metadata restored to upstream default and enabled=false kept, got %+v", restored)
	}

	// 批量停用“卫视”分组：不应打上 customized，且重新同步后仍保持停用
	affected, err := LiveSvc.BatchSetChannelsEnabled(model.LiveChannelBatchEnabledReq{
		Group:   "卫视",
		Enabled: false,
	})
	if err != nil || affected != 2 {
		t.Fatalf("expected 2 affected in group, got %d err=%v", affected, err)
	}
	if _, err := LiveSvc.syncSourceRecord(&src); err != nil {
		t.Fatalf("sync after group disable: %v", err)
	}
	afterDisableSync, err := LiveSvc.ListManageChannels("", "", "all", 1, 20)
	if err != nil {
		t.Fatalf("list after disable sync: %v", err)
	}
	for _, item := range afterDisableSync.Items {
		if item.Customized {
			t.Fatalf("toggle enabled should not mark customized, got %+v", item)
		}
	}
	enabledList, err := LiveSvc.ListManageChannels("", "", "true", 1, 20)
	if err != nil || enabledList.Total != 0 {
		t.Fatalf("expected 0 enabled channels after disabling all, got %d err=%v", enabledList.Total, err)
	}
}

func TestManageChannels_DuplicateStreamURLAcrossGroups(t *testing.T) {
	setupLiveTestEnv(t)

	const dupURL = "http://stream.local/shared.m3u8"
	m3u := strings.Join([]string{
		"#EXTM3U",
		`#EXTINF:-1 tvg-id="c1" group-title="央视",CCTV-1`,
		dupURL,
		`#EXTINF:-1 tvg-id="c1" group-title="推荐",CCTV-1 推荐`,
		dupURL,
	}, "\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(m3u))
	}))
	defer srv.Close()

	src := model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            model.LiveSourceKindM3U,
		URI:             srv.URL + "/m3u",
		Enabled:         true,
	}
	if err := db.Mdb.Create(&src).Error; err != nil {
		t.Fatalf("create source: %v", err)
	}
	if _, err := LiveSvc.syncSourceRecord(&src); err != nil {
		t.Fatalf("initial sync: %v", err)
	}

	page, err := LiveSvc.ListManageChannels("", "", "all", 1, 10)
	if err != nil || page.Total != 2 {
		t.Fatalf("expected 2 rows, got %d err=%v", page.Total, err)
	}
	var recID uint
	for _, it := range page.Items {
		if it.GroupName == "推荐" && len(it.Streams) > 0 {
			recID = it.Streams[0].ID
		}
	}
	if _, err := LiveSvc.UpdateManageChannel(recID, model.LiveChannelUpdateReq{
		Name:      "CCTV-1 推荐",
		GroupName: "推荐",
		Sort:      1,
		Enabled:   false,
	}); err != nil {
		t.Fatalf("disable 推荐 row: %v", err)
	}
	if _, err := LiveSvc.syncSourceRecord(&src); err != nil {
		t.Fatalf("re-sync: %v", err)
	}

	after, err := LiveSvc.ListManageChannels("", "", "all", 1, 10)
	if err != nil || after.Total != 2 {
		t.Fatalf("expected 2 rows after re-sync, got %d err=%v", after.Total, err)
	}
	byGroup := map[string]model.LiveManageChannelGroupVO{}
	for _, it := range after.Items {
		byGroup[it.GroupName] = it
	}
	if !byGroup["央视"].Enabled || byGroup["推荐"].Enabled {
		t.Fatalf("expected 央视 enabled and 推荐 disabled, got 央视=%v 推荐=%v", byGroup["央视"].Enabled, byGroup["推荐"].Enabled)
	}
}

func TestLogoProxy_ProxiesAllHTTPURLs(t *testing.T) {
	setupLiveTestEnv(t)

	if !shouldProxyLogo("http://127.0.0.1:8080/m3u", "http://127.0.0.1:8080/logo.png") {
		t.Fatalf("expected same-origin http internal logo to be proxied")
	}
	if shouldProxyLogo("https://example.com/m3u", "http://127.0.0.1:9999/secret.png") {
		t.Fatalf("expected cross-origin internal logo rejected")
	}
	if shouldProxyLogo("http://169.254.169.254/m3u", "http://169.254.169.254/latest/meta-data/") {
		t.Fatalf("expected metadata logo rejected")
	}
	if !shouldProxyLogo("https://example.com/m3u", "http://img.example.com/1.png") {
		t.Fatalf("expected http public logo to be proxied")
	}
	if shouldProxyLogo("https://example.com/m3u", "https://img.example.com/1.png") {
		t.Fatalf("expected https logo not proxied")
	}

	src := model.LiveSource{
		ManagedKey: model.LiveManagedKeyIPTVApi,
		Name:       defaultIPTVApiName,
		Kind:       model.LiveSourceKindM3U,
		URI:        "https://example.com/m3u",
		Enabled:    true,
	}
	if err := db.Mdb.Create(&src).Error; err != nil {
		t.Fatalf("create source: %v", err)
	}
	ch := model.LiveChannel{
		SourceID:  src.ID,
		GroupName: "央视",
		Name:      "CCTV1",
		NormName:  "CCTV1",
		Logo:      "http://img.example.com/logo.png",
		StreamURL: "https://example.com/live.m3u8",
		Enabled:   true,
	}
	if err := db.Mdb.Create(&ch).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	crossCh := model.LiveChannel{
		SourceID:  src.ID,
		GroupName: "央视",
		Name:      "CCTV2",
		NormName:  "CCTV2",
		Logo:      "http://127.0.0.1:9999/secret.png",
		StreamURL: "https://example.com/live2.m3u8",
		Enabled:   true,
	}
	if err := db.Mdb.Create(&crossCh).Error; err != nil {
		t.Fatalf("create cross channel: %v", err)
	}
	pub, err := LiveSvc.GetPublicChannels()
	if err != nil || len(pub.Channels) != 2 {
		t.Fatalf("unexpected channels: %+v err=%v", pub.Channels, err)
	}
	if !strings.HasPrefix(pub.Channels[0].Logo, "/api/live/logo/") {
		t.Fatalf("expected public http logo proxied, got %q", pub.Channels[0].Logo)
	}
	if _, ok, _ := lookupProxiedLogo(computeLogoHash(ch.Logo)); !ok {
		t.Fatalf("expected public http logo present in proxy allowlist")
	}
	if strings.HasPrefix(pub.Channels[1].Logo, "/api/live/logo/") {
		t.Fatalf("expected cross-origin internal logo not proxied, got %q", pub.Channels[1].Logo)
	}
	if _, ok, _ := lookupProxiedLogo(computeLogoHash(crossCh.Logo)); ok {
		t.Fatalf("expected cross-origin internal logo absent from proxy allowlist")
	}
}

func TestProvideHandlers_LiveEpgXMLAndDIYP(t *testing.T) {
	setupLiveTestEnv(t)
	prevProxies := config.TrustedProxies
	config.TrustedProxies = []string{"127.0.0.1"}
	t.Cleanup(func() { config.TrustedProxies = prevProxies })

	src := model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            model.LiveSourceKindM3U,
		URI:             "http://127.0.0.1:8080/m3u",
		Enabled:         true,
	}
	if err := db.Mdb.Create(&src).Error; err != nil {
		t.Fatalf("create source: %v", err)
	}
	if err := db.Mdb.Create(&model.LiveChannel{
		SourceID:  src.ID,
		GroupName: "央视",
		Name:      "CCTV1",
		NormName:  "CCTV1",
		Logo:      "http://127.0.0.1:8080/logo.png",
		StreamURL: "https://example.com/cctv1.m3u8",
		Enabled:   true,
	}).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	day := parseTargetDay("")
	epgIndexCache.set("", &epgIndex{
		UpdatedAt:    time.Now().Unix(),
		SourceCount:  1,
		ChannelCount: 1,
		ProgramCount: 1,
		DisplayNames: map[string]string{"CCTV1": "CCTV1"},
		AliasToKey:   map[string]string{"cctv1": "CCTV1"},
		ByKey: map[string][]model.LiveEpgProgramVO{
			"CCTV1": {{Start: day.Unix() + 3600, End: day.Unix() + 7200, Title: "早间新闻"}},
		},
	}, 0)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/provide/live", LiveHd.HandleProvideLive)
	r.GET("/api/provide/live/epg.xml", LiveHd.HandleProvideEpgXML)
	r.GET("/api/provide/live/epg.xml.gz", LiveHd.HandleProvideEpgXML)
	r.GET("/api/provide/live/epg/diyp", LiveHd.HandleProvideEpgDIYP)

	// M3U + 可信反向代理头
	req := httptest.NewRequest(http.MethodGet, "/api/provide/live?format=m3u&key=abc", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Host = "server:8080"
	req.Header.Set("X-Forwarded-Host", "tv.example.com")
	req.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `x-tvg-url="https://tv.example.com/api/provide/live/epg.xml?key=abc"`) {
		t.Fatalf("unexpected m3u provide response: code=%d body=%s", w.Code, body)
	}
	if !strings.Contains(body, "https://tv.example.com/api/live/logo/") {
		t.Fatalf("expected proxied logo with forwarded host, got %s", body)
	}

	// 非法 X-Forwarded-Proto 不得注入
	badReq := httptest.NewRequest(http.MethodGet, "/api/provide/live?format=m3u", nil)
	badReq.RemoteAddr = "127.0.0.1:12345"
	badReq.Header.Set("X-Forwarded-Proto", "javascript")
	badW := httptest.NewRecorder()
	r.ServeHTTP(badW, badReq)
	if strings.Contains(badW.Body.String(), "javascript://") {
		t.Fatalf("invalid forwarded proto leaked into m3u: %s", badW.Body.String())
	}

	// XMLTV 明文与 gzip
	xmlW := httptest.NewRecorder()
	r.ServeHTTP(xmlW, httptest.NewRequest(http.MethodGet, "/api/provide/live/epg.xml", nil))
	if xmlW.Code != http.StatusOK || !strings.Contains(xmlW.Body.String(), "早间新闻") {
		t.Fatalf("unexpected epg.xml response: code=%d body=%s", xmlW.Code, xmlW.Body.String())
	}
	gzW := httptest.NewRecorder()
	r.ServeHTTP(gzW, httptest.NewRequest(http.MethodGet, "/api/provide/live/epg.xml.gz", nil))
	gzReader, err := gzip.NewReader(bytes.NewReader(gzW.Body.Bytes()))
	if err != nil {
		t.Fatalf("epg.xml.gz not valid gzip: %v", err)
	}
	rawGZ, _ := io.ReadAll(gzReader)
	_ = gzReader.Close()
	if gzW.Code != http.StatusOK || !strings.Contains(string(rawGZ), "早间新闻") {
		t.Fatalf("unexpected epg.xml.gz content: code=%d body=%s", gzW.Code, string(rawGZ))
	}

	// DIYP JSON
	diypW := httptest.NewRecorder()
	r.ServeHTTP(diypW, httptest.NewRequest(http.MethodGet, "/api/provide/live/epg/diyp?ch=CCTV1&date="+day.Format("2006-01-02"), nil))
	var diyp struct {
		ChannelName string              `json:"channel_name"`
		EpgData     []map[string]string `json:"epg_data"`
	}
	if err := json.Unmarshal(diypW.Body.Bytes(), &diyp); err != nil || len(diyp.EpgData) != 1 || diyp.EpgData[0]["title"] != "早间新闻" {
		t.Fatalf("unexpected diyp response: err=%v body=%s", err, diypW.Body.String())
	}
}

func TestAggregateAndManage_TvgNameMergeAndStreamCounts(t *testing.T) {
	setupLiveTestEnv(t)

	src := model.LiveSource{
		ManagedKey: model.LiveManagedKeyIPTVApi,
		Name:       defaultIPTVApiName,
		Kind:       model.LiveSourceKindM3U,
		Enabled:    true,
	}
	if err := db.Mdb.Create(&src).Error; err != nil {
		t.Fatalf("create source: %v", err)
	}
	rows := []model.LiveChannel{
		{SourceID: src.ID, GroupName: "央视", Name: "CCTV-1 综合", NormName: "CCTV1综合", MergeKey: "CCTV1", TvgName: "CCTV-1", StreamURL: "https://a.example/1.m3u8", Enabled: true, Sort: 0},
		{SourceID: src.ID, GroupName: "央视", Name: "CCTV1", NormName: "CCTV1", MergeKey: "CCTV1", TvgName: "CCTV-1", StreamURL: "https://b.example/1.m3u8", Enabled: true, Sort: 1},
		{SourceID: src.ID, GroupName: "卫视", Name: "湖南卫视", NormName: "湖南卫视", MergeKey: "湖南卫视", StreamURL: "https://c.example/hn.m3u8", Enabled: true, Sort: 2},
		{SourceID: src.ID, GroupName: "卫视", Name: "湖南卫视 HD", NormName: "湖南卫视", MergeKey: "湖南卫视", StreamURL: "https://d.example/hn.m3u8", Enabled: true, Sort: 3},
	}
	if err := db.Mdb.Create(&rows).Error; err != nil {
		t.Fatalf("create channels: %v", err)
	}

	pub, err := LiveSvc.GetPublicChannels()
	if err != nil || len(pub.Channels) != 2 {
		t.Fatalf("expected 2 merged channels, got %d err=%v channels=%+v", len(pub.Channels), err, pub.Channels)
	}
	if pub.Channels[0].Key != "CCTV1" || len(pub.Channels[0].Streams) != 2 {
		t.Fatalf("expected CCTV1 with 2 streams via tvg-name merge, got %+v", pub.Channels[0])
	}
	if pub.Channels[1].Key != "湖南卫视" || len(pub.Channels[1].Streams) != 2 {
		t.Fatalf("expected 湖南卫视 with 2 streams, got %+v", pub.Channels[1])
	}

	manage, err := LiveSvc.ListManageChannels("", "", "all", 1, 10)
	if err != nil || manage.Total != 2 || len(manage.Items) != 2 {
		t.Fatalf("unexpected aggregated manage list: total=%d len=%d err=%v", manage.Total, len(manage.Items), err)
	}
	for _, it := range manage.Items {
		if it.TotalCount != 2 || it.EnabledCount != 2 || !it.Enabled || len(it.Streams) != 2 {
			t.Fatalf("expected 2/2 enabled streams for %s, got %+v", it.Key, it)
		}
	}

	// 按聚合频道 mergeKeys 一键停用 CCTV1 全部线路，前台应立即不可见
	affected, err := LiveSvc.BatchSetChannelsEnabled(model.LiveChannelBatchEnabledReq{
		MergeKeys: []string{"CCTV1"},
		Enabled:   false,
	})
	if err != nil || affected != 2 {
		t.Fatalf("expected 2 streams disabled for CCTV1, got affected=%d err=%v", affected, err)
	}
	pubAfter, err := LiveSvc.GetPublicChannels()
	if err != nil || len(pubAfter.Channels) != 1 || pubAfter.Channels[0].Key != "湖南卫视" {
		t.Fatalf("expected CCTV1 hidden from public channels immediately, got %+v err=%v", pubAfter.Channels, err)
	}
}

func TestLogoProxy_CacheAndSingleflightAndConcurrentSave(t *testing.T) {
	setupLiveTestEnv(t)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(30 * time.Millisecond)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	}))
	defer srv.Close()

	h := computeLogoHash(srv.URL + "/logo.png")
	resetProxiedLogosIfVersion(liveChannelsCache.version(), map[string]logoProxyEntry{
		h: {targetURL: srv.URL + "/logo.png"},
	})

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if data, ct, err := LiveSvc.FetchProxiedLogo(h); err != nil || len(data) == 0 || ct != "image/png" {
				t.Errorf("FetchProxiedLogo failed: err=%v ct=%q len=%d", err, ct, len(data))
			}
		}()
	}
	wg.Wait()
	// 再次读取应命中缓存
	if _, _, err := LiveSvc.FetchProxiedLogo(h); err != nil {
		t.Fatalf("cached fetch failed: %v", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 upstream fetch via singleflight+cache, got %d", got)
	}

	// 跨源与同源内网 EPG 地址均允许收入，但 AuthToken 仅对同源地址附带
	if err := db.Mdb.Create(&model.LiveSource{
		ManagedKey: model.LiveManagedKeyIPTVApi,
		Name:       defaultIPTVApiName,
		Kind:       model.LiveSourceKindM3U,
		URI:        "http://iptv-api:8080/m3u",
		AuthToken:  "src-tok",
		EpgURL:     "http://127.0.0.1:9999/other.xml,http://iptv-api:8080/epg.xml",
		Enabled:    true,
	}).Error; err != nil {
		t.Fatalf("seed source: %v", err)
	}
	targets := collectEpgTargets()
	if len(targets) != 2 || targets[0].token != "" || targets[1].token != "src-tok" {
		t.Fatalf("expected both EPG targets with token only on same-origin, got %+v", targets)
	}

	// 并发首次保存配置只能保留一条托管记录
	db.Mdb.Where("1 = 1").Delete(&model.LiveSource{})
	DropLiveCache()
	var saveWg sync.WaitGroup
	for i := 0; i < 6; i++ {
		saveWg.Add(1)
		go func() {
			defer saveWg.Done()
			_, _, _, _ = LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
				Enabled:         false,
				BaseURL:         "http://iptv-api:8080",
				ListPath:        "/m3u",
			})
		}()
	}
	saveWg.Wait()
	var count int64
	if err := db.Mdb.Model(&model.LiveSource{}).Where("managed_key = ?", model.LiveManagedKeyIPTVApi).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("expected exactly 1 managed iptv_api row under concurrent saves, got count=%d err=%v", count, err)
	}

	// 锁外迟到写回 Redis 时若版本号已因 drop 推进，应自动删除旧键防止脏缓存残留
	var cache gzipCache[string]
	const testKey = "test:live:stale-write"
	staleVer := cache.version()
	cache.drop(testKey)
	encoded := encodeGzipIfEnabled(testKey, "stale-value")
	cache.writeRedisAndVerify(staleVer, testKey, encoded, time.Minute)
	if exists, err := db.Rdb.Exists(db.Cxt, testKey).Result(); err != nil || exists != 0 {
		t.Fatalf("expected stale redis write cleaned up after version bump, exists=%d err=%v", exists, err)
	}
}

func TestRunScheduledSync_DisabledBusyAndEpgError(t *testing.T) {
	setupLiveTestEnv(t)

	// 1. 未启用 IPTV-API：定时静默跳过，手动返回错误
	if executed, err := LiveSvc.RunScheduledSync(false); executed || err != nil {
		t.Fatalf("disabled scheduled sync want (false, nil), got (%v, %v)", executed, err)
	}
	if executed, err := LiveSvc.RunScheduledSync(true); executed || err == nil {
		t.Fatalf("disabled manual sync want (false, err), got (%v, %v)", executed, err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/m3u", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1 group-title=\"央视\",CCTV1\nhttps://stream.example/cctv1.m3u8\n"))
	})
	mux.HandleFunc("/epg.xml", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "epg down", http.StatusInternalServerError)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	if err := db.Mdb.Create(&model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            model.LiveSourceKindM3U,
		URI:             srv.URL + "/m3u",
		CustomEpgURL:    srv.URL + "/epg.xml",
		Enabled:         true,
	}).Error; err != nil {
		t.Fatalf("seed source: %v", err)
	}
	DropLiveCache()

	// 2. 与手动同步撞车：定时应跳过且不报失败告警；手动应返回 executed=false 与忙碌错误
	setLiveSyncStateForTest(true, false)
	executed, err := LiveSvc.RunScheduledSync(false)
	if executed || err != nil {
		setLiveSyncStateForTest(false, false)
		t.Fatalf("busy scheduled sync want (false, nil), got (%v, %v)", executed, err)
	}
	executedManual, errManual := LiveSvc.RunScheduledSync(true)
	setLiveSyncStateForTest(false, false)
	if executedManual || !errors.Is(errManual, ErrLiveSyncRunning) {
		t.Fatalf("busy manual scheduled sync want (false, ErrLiveSyncRunning), got (%v, %v)", executedManual, errManual)
	}

	// 3. 频道成功但 EPG 失败：不得静默吞掉，必须返回 (true, err)
	executed, err = LiveSvc.RunScheduledSync(false)
	if !executed || err == nil || !strings.Contains(err.Error(), "EPG 刷新失败") {
		t.Fatalf("epg failure scheduled sync want (true, EPG err), got (%v, %v)", executed, err)
	}
}

func TestLiveReviewFixes_RedirectBackupLogoAndVersionGuards(t *testing.T) {
	setupLiveTestEnv(t)

	// 1. 重定向安全：同源保留 Authorization；私网跨端口与公网->私网重定向必须拒绝；公网跨源重定向剥离 Authorization
	var targetHit atomic.Bool
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHit.Store(true)
		_, _ = w.Write([]byte("secret"))
	}))
	defer targetSrv.Close()

	var sameOriginAuth string
	var originSrv *httptest.Server
	originSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cross":
			http.Redirect(w, r, targetSrv.URL+"/dest", http.StatusFound)
		case "/same":
			http.Redirect(w, r, originSrv.URL+"/same-dest", http.StatusFound)
		case "/same-dest":
			sameOriginAuth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte("ok"))
		}
	}))
	defer originSrv.Close()

	client := newLiveHTTPClient(5*time.Second, "")
	pubOrigin := httptest.NewRequest(http.MethodGet, "https://public.example.com/m3u", nil)
	pubToPriv := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:6379/", nil)
	pubToPriv.Header.Set("Authorization", "Bearer secret-tok")
	if err := client.CheckRedirect(pubToPriv, []*http.Request{pubOrigin}); err != nil {
		t.Fatalf("expected public->private redirect allowed, got %v", err)
	}
	if pubToPriv.Header.Get("Authorization") != "" {
		t.Fatalf("expected Authorization stripped on cross-origin redirect, got %q", pubToPriv.Header.Get("Authorization"))
	}
	if _, _, err := liveGETBytes(originSrv.URL+"/cross", 5*time.Second, 1024, "secret-tok"); err != nil || !targetHit.Load() {
		t.Fatalf("expected cross-port private redirect allowed, err=%v targetHit=%v", err, targetHit.Load())
	}
	pubToPub := httptest.NewRequest(http.MethodGet, "https://other.example.com/m3u", nil)
	pubToPub.Header.Set("Authorization", "Bearer secret-tok")
	if err := client.CheckRedirect(pubToPub, []*http.Request{pubOrigin}); err != nil {
		t.Fatalf("expected public->public redirect allowed, got %v", err)
	}
	if pubToPub.Header.Get("Authorization") != "" {
		t.Fatalf("expected Authorization stripped on cross-origin public redirect, got %q", pubToPub.Header.Get("Authorization"))
	}
	if _, _, err := liveGETBytes(originSrv.URL+"/same", 5*time.Second, 1024, "secret-tok"); err != nil {
		t.Fatalf("same-origin redirect request failed: %v", err)
	}
	if sameOriginAuth != "Bearer secret-tok" {
		t.Fatalf("expected Authorization preserved on same-origin redirect, got %q", sameOriginAuth)
	}

	// 2. ImportIPTVApiBackup 导入空配置时必须停用并清空已有启用源及缓存
	if err := db.Mdb.Create(&model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            model.LiveSourceKindM3U,
		URI:             originSrv.URL + "/m3u",
		CustomEpgURL:    originSrv.URL + "/epg.xml",
		AuthToken:       "old-tok",
		Enabled:         true,
	}).Error; err != nil {
		t.Fatalf("seed enabled source: %v", err)
	}
	DropLiveCache()
	if !LiveSvc.IsIPTVApiEnabled() {
		t.Fatalf("expected enabled before empty backup import")
	}
	if err := LiveSvc.ImportIPTVApiBackup(&model.LiveIPTVApiConfig{Enabled: false, BaseURL: ""}); err != nil {
		t.Fatalf("ImportIPTVApiBackup empty failed: %v", err)
	}
	if LiveSvc.IsIPTVApiEnabled() {
		t.Fatalf("expected IsIPTVApiEnabled=false after importing empty backup")
	}
	cfgAfter, err := LiveSvc.GetIPTVApiConfig()
	if err != nil || cfgAfter.Enabled || cfgAfter.BaseURL != "" || cfgAfter.AuthTokenConfigured {
		t.Fatalf("expected managed source disabled and cleared, got %+v err=%v", cfgAfter, err)
	}

	// 3. UpdateManageChannel 必须拒绝非法台标协议与畸形地址
	var src model.LiveSource
	if err := db.Mdb.Where("managed_key = ?", model.LiveManagedKeyIPTVApi).First(&src).Error; err != nil {
		t.Fatalf("load source: %v", err)
	}
	ch := model.LiveChannel{
		SourceID:  src.ID,
		GroupName: "央视",
		Name:      "CCTV1",
		NormName:  "CCTV1",
		MergeKey:  "CCTV1",
		StreamURL: "https://stream.example/cctv1.m3u8",
		Enabled:   true,
	}
	if err := db.Mdb.Create(&ch).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	for _, badLogo := range []string{"javascript:alert(1)", "data:image/png;base64,abc", "http://", "https://example.com/a b.png"} {
		if _, err := LiveSvc.UpdateManageChannel(ch.ID, model.LiveChannelUpdateReq{
			Name:      "CCTV1",
			GroupName: "央视",
			Logo:      badLogo,
			Enabled:   true,
		}); err == nil {
			t.Fatalf("expected invalid logo %q rejected", badLogo)
		}
	}
	if updated, err := LiveSvc.UpdateManageChannel(ch.ID, model.LiveChannelUpdateReq{
		Name:      "CCTV1",
		GroupName: "央视",
		Logo:      "https://img.example/cctv1.png",
		Enabled:   true,
	}); err != nil || updated.Logo != "https://img.example/cctv1.png" {
		t.Fatalf("expected valid logo accepted, got %+v err=%v", updated, err)
	}

	// 4. resetProxiedLogosIfVersion 在 DropLiveCache 推进版本后拒绝写回旧白名单
	staleVer := liveChannelsCache.version()
	DropLiveCache()
	staleHash := computeLogoHash("http://127.0.0.1:8080/stale.png")
	if ok := resetProxiedLogosIfVersion(staleVer, map[string]logoProxyEntry{
		staleHash: {targetURL: "http://127.0.0.1:8080/stale.png", token: "revoked"},
	}); ok {
		t.Fatalf("expected stale logo proxy write rejected after DropLiveCache")
	}
	if _, exists, loaded := lookupProxiedLogo(staleHash); exists || loaded {
		t.Fatalf("expected stale logo entry not installed, exists=%v loaded=%v", exists, loaded)
	}
}

func TestSyncSourceRecord_SkipsStaleWriteWhenConfigChanges(t *testing.T) {
	setupLiveTestEnv(t)

	var epgHits atomic.Int32
	fetchStarted := make(chan struct{}, 1)
	releaseFetch := make(chan struct{})
	var failOldFetch atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old.m3u":
			select {
			case fetchStarted <- struct{}{}:
			default:
			}
			<-releaseFetch
			if failOldFetch.Load() {
				http.Error(w, "old boom", http.StatusInternalServerError)
				return
			}
			fmt.Fprintf(w, "#EXTM3U x-tvg-url=\"%s/old-epg.xml\"\n#EXTINF:-1 group-title=\"旧组\",旧频道\nhttps://old.example/1.m3u8\n", srv.URL)
		case "/old-epg.xml":
			epgHits.Add(1)
			_, _ = w.Write([]byte(`<tv></tv>`))
		case "/new.m3u":
			fmt.Fprintf(w, "#EXTM3U x-tvg-url=\"%s/new-epg.xml\"\n#EXTINF:-1 group-title=\"新组\",新频道\nhttps://new.example/1.m3u8\n", srv.URL)
		}
	}))
	defer srv.Close()

	src := model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            model.LiveSourceKindM3U,
		URI:             srv.URL + "/old.m3u",
		Enabled:         true,
	}
	if err := db.Mdb.Create(&src).Error; err != nil {
		t.Fatalf("seed source: %v", err)
	}

	// 场景 1：旧同步拉取途中管理员保存了新地址（并发）
	done := make(chan struct {
		executed bool
		err      error
	}, 1)
	go func() {
		exec, err := LiveSvc.RunScheduledSync(false)
		done <- struct {
			executed bool
			err      error
		}{exec, err}
	}()
	<-fetchStarted

	// 模拟新配置已落库并写入新频道数据
	if err := db.Mdb.Model(&model.LiveSource{}).Where("id = ?", src.ID).Updates(map[string]any{
		"uri":           srv.URL + "/new.m3u",
		"epg_url":       srv.URL + "/new-epg.xml",
		"channel_count": 1,
		"last_error":    "",
	}).Error; err != nil {
		t.Fatalf("update source to new config: %v", err)
	}
	if err := db.Mdb.Create(&model.LiveChannel{
		SourceID:  src.ID,
		GroupName: "新组",
		Name:      "新频道",
		NormName:  "新频道",
		MergeKey:  "新频道",
		StreamURL: "https://new.example/1.m3u8",
		Enabled:   true,
	}).Error; err != nil {
		t.Fatalf("seed new channel: %v", err)
	}
	close(releaseFetch)

	res := <-done
	if res.executed || res.err != nil {
		t.Fatalf("expected stale scheduled sync skipped with (false, nil), got (%v, %v)", res.executed, res.err)
	}
	if epgHits.Load() != 0 {
		t.Fatalf("expected RefreshEpg skipped for stale sync, got %d hits", epgHits.Load())
	}
	var gotSrc model.LiveSource
	if err := db.Mdb.First(&gotSrc, src.ID).Error; err != nil {
		t.Fatalf("reload source: %v", err)
	}
	if gotSrc.EpgURL != srv.URL+"/new-epg.xml" || gotSrc.ChannelCount != 1 {
		t.Fatalf("expected new source metadata preserved, got %+v", gotSrc)
	}
	var chs []model.LiveChannel
	if err := db.Mdb.Where("source_id = ?", src.ID).Find(&chs).Error; err != nil {
		t.Fatalf("list channels: %v", err)
	}
	if len(chs) != 1 || chs[0].Name != "新频道" {
		t.Fatalf("expected new channel preserved, got %+v", chs)
	}

	// 场景 2：旧快照拉取失败时，不得将 last_error 写到新配置上
	failOldFetch.Store(true)
	releaseFetch = make(chan struct{})
	close(releaseFetch)
	oldSnap := src // URI 仍为 old.m3u
	_, err := LiveSvc.syncSourceRecord(&oldSnap)
	if err == nil || errors.Is(err, errLiveSyncStale) {
		t.Fatalf("expected fetch error from old url, got %v", err)
	}
	if err := db.Mdb.First(&gotSrc, src.ID).Error; err != nil {
		t.Fatalf("reload source after failed old fetch: %v", err)
	}
	if gotSrc.LastError != "" {
		t.Fatalf("expected new source last_error untouched, got %q", gotSrc.LastError)
	}
}

func TestRefreshEpgAndSwitchSource_NoStaleCacheOrOldChannels(t *testing.T) {
	setupLiveTestEnv(t)

	// 1. EPG 刷新期间触发 DropEpgCache 后，旧索引不得写回内存或 Redis
	verBefore := epgIndexCache.version()
	DropEpgCache()
	staleIdx := &epgIndex{
		UpdatedAt:    time.Now().Unix(),
		SourceCount:  1,
		ChannelCount: 1,
		ProgramCount: 1,
		ByKey:        map[string][]model.LiveEpgProgramVO{"CCTV1": {{Title: "过期节目", Start: 1, End: 2}}},
	}
	if persistEpgIndexIfVersion(verBefore, staleIdx) {
		t.Fatalf("expected persistEpgIndexIfVersion rejected after DropEpgCache")
	}
	if got := loadEpgIndex(); got != nil {
		t.Fatalf("expected no stale epg index persisted, got %+v", got)
	}

	// 2. 切换源地址（保存撞锁或导入新备份）必须立即清空旧源频道与同步状态
	src := model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            model.LiveSourceKindM3U,
		URI:             "http://old-src.local:8080/m3u",
		EpgURL:          "http://old-src.local:8080/epg.xml",
		ChannelCount:    1,
		LastSyncAt:      123456,
		LastError:       "old err",
		Enabled:         true,
	}
	if err := db.Mdb.Create(&src).Error; err != nil {
		t.Fatalf("seed source: %v", err)
	}
	if err := db.Mdb.Create(&model.LiveChannel{
		SourceID:  src.ID,
		GroupName: "旧组",
		Name:      "旧频道",
		NormName:  "旧频道",
		MergeKey:  "旧频道",
		StreamURL: "http://old-src.local:8080/1.m3u8",
		Enabled:   true,
	}).Error; err != nil {
		t.Fatalf("seed old channel: %v", err)
	}

	setLiveSyncStateForTest(true, false)
	saved, warn, didSync, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
		Enabled:         true,
		BaseURL:         "http://new-src.local:8080",
		ListPath:        "/m3u",
	})
	liveSyncStateMu.Lock()
	pendingAfterBusySave := liveSyncPending
	liveSyncRunning = false
	liveSyncPending = false
	liveSyncStateMu.Unlock()
	if !pendingAfterBusySave {
		t.Fatal("expected liveSyncPending=true when SaveIPTVApiConfig hits busy sync lock")
	}
	if err != nil || didSync || warn == "" || saved.ChannelCount != 0 || saved.LastSyncAt != 0 {
		t.Fatalf("expected source reset on switch even when sync busy: saved=%+v warn=%q didSync=%v err=%v", saved, warn, didSync, err)
	}
	var chCount int64
	if err := db.Mdb.Model(&model.LiveChannel{}).Where("source_id = ?", src.ID).Count(&chCount).Error; err != nil || chCount != 0 {
		t.Fatalf("expected old channels cleared after source switch, count=%d err=%v", chCount, err)
	}

	// 导入新备份同样清空旧源频道与同步状态
	if err := db.Mdb.Create(&model.LiveChannel{
		SourceID:  src.ID,
		GroupName: "旧组2",
		Name:      "旧频道2",
		NormName:  "旧频道2",
		MergeKey:  "旧频道2",
		StreamURL: "http://new-src.local:8080/2.m3u8",
		Enabled:   true,
	}).Error; err != nil {
		t.Fatalf("seed old channel 2: %v", err)
	}
	if err := db.Mdb.Model(&model.LiveSource{}).Where("id = ?", src.ID).Updates(map[string]any{
		"epg_url":       "http://new-src.local:8080/epg.xml",
		"channel_count": 1,
		"last_sync_at":  654321,
	}).Error; err != nil {
		t.Fatalf("seed source stats: %v", err)
	}
	if err := LiveSvc.ImportIPTVApiBackup(&model.LiveIPTVApiConfig{
		Enabled:         true,
		BaseURL:         "http://backup-src.local:8080",
		ListPath:        "/m3u",
	}); err != nil {
		t.Fatalf("ImportIPTVApiBackup switch failed: %v", err)
	}
	if err := db.Mdb.Model(&model.LiveChannel{}).Where("source_id = ?", src.ID).Count(&chCount).Error; err != nil || chCount != 0 {
		t.Fatalf("expected old channels cleared after backup import switch, count=%d err=%v", chCount, err)
	}
	var gotSrc model.LiveSource
	if err := db.Mdb.First(&gotSrc, src.ID).Error; err != nil {
		t.Fatalf("reload source: %v", err)
	}
	if gotSrc.EpgURL != "" || gotSrc.ChannelCount != 0 || gotSrc.LastSyncAt != 0 || gotSrc.LastError != "" {
		t.Fatalf("expected source runtime state cleared after backup import switch, got %+v", gotSrc)
	}
}

func TestSaveIPTVApiConfig_StaleSyncReportsFailure(t *testing.T) {
	setupLiveTestEnv(t)

	fetchStarted := make(chan struct{}, 1)
	releaseFetch := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/old.m3u" {
			http.NotFound(w, r)
			return
		}
		select {
		case fetchStarted <- struct{}{}:
		default:
		}
		<-releaseFetch
		fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1 group-title=\"旧组\",旧频道\nhttps://old.example/1.m3u8\n")
	}))
	defer srv.Close()

	src := model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            model.LiveSourceKindM3U,
		URI:             srv.URL + "/old.m3u",
		Enabled:         true,
	}
	if err := db.Mdb.Create(&src).Error; err != nil {
		t.Fatalf("seed source: %v", err)
	}

	type saveResult struct {
		warn    string
		didSync bool
		err     error
	}
	done := make(chan saveResult, 1)
	go func() {
		_, warn, didSync, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
			Enabled:         true,
			BaseURL:         srv.URL,
			ListPath:        "/old.m3u",
		})
		done <- saveResult{warn: warn, didSync: didSync, err: err}
	}()
	<-fetchStarted

	if err := db.Mdb.Model(&model.LiveSource{}).Where("id = ?", src.ID).Update("uri", srv.URL+"/new.m3u").Error; err != nil {
		t.Fatalf("change uri during sync: %v", err)
	}
	close(releaseFetch)

	res := <-done
	if res.err != nil || res.didSync || res.warn != errLiveSyncStale.Error() {
		t.Fatalf("expected stale save to report failure, got didSync=%v warn=%q err=%v", res.didSync, res.warn, res.err)
	}
}

func TestLiveMinimalReviewFixes(t *testing.T) {
	setupLiveTestEnv(t)

	// 1. setIfVersion 写入成功后必须递增版本，避免旧并发构建通过版本复核写回旧快照
	var c gzipCache[string]
	v0 := c.version()
	if !c.setIfVersion(v0, "", "v1", time.Minute) {
		t.Fatalf("expected setIfVersion to succeed on matching version")
	}
	if c.version() <= v0 {
		t.Fatalf("expected version incremented after setIfVersion, before=%d after=%d", v0, c.version())
	}

	// 2. looksLikeXMLTV 拒绝 HTML 200 误报，识别 XMLTV 明文与截断 gzip
	if looksLikeXMLTV([]byte("<html><body>login</body></html>")) {
		t.Fatalf("expected HTML page rejected by looksLikeXMLTV")
	}
	if !looksLikeXMLTV([]byte(`<?xml version="1.0"?><tv></tv>`)) {
		t.Fatalf("expected XMLTV accepted by looksLikeXMLTV")
	}
	var sampleGz bytes.Buffer
	sgw := gzip.NewWriter(&sampleGz)
	_, _ = sgw.Write([]byte(`<?xml version="1.0"?><tv><channel id="1"></channel></tv>`))
	_ = sgw.Close()
	if !looksLikeXMLTV(sampleGz.Bytes()) {
		t.Fatalf("expected gzipped XMLTV accepted by looksLikeXMLTV")
	}

	// 3. Redis 中的 EPG XML 缓存为 gzip 格式，且可被明文与 gzip 接口共同复用
	day := time.Now().In(epgLocSH)
	epgIndexCache.set(config.LiveEpgIndexCacheKey, &epgIndex{
		UpdatedAt:    time.Now().Unix(),
		SourceCount:  1,
		ChannelCount: 1,
		ProgramCount: 1,
		DisplayNames: map[string]string{"CCTV1": "CCTV1"},
		AliasToKey:   map[string]string{"cctv1": "CCTV1"},
		ByKey: map[string][]model.LiveEpgProgramVO{
			"CCTV1": {{Start: day.Unix(), End: day.Unix() + 3600, Title: "晚间新闻"}},
		},
	}, epgCacheTTL)
	gzBytes, err := LiveSvc.BuildEpgXMLGzip()
	if err != nil || len(gzBytes) < 2 || gzBytes[0] != 0x1f || gzBytes[1] != 0x8b {
		t.Fatalf("expected gzip EPG XML bytes, len=%d err=%v", len(gzBytes), err)
	}
	cachedRaw, err := db.Rdb.Get(context.Background(), config.LiveEpgXMLCacheKey).Bytes()
	if err != nil || len(cachedRaw) < 2 || cachedRaw[0] != 0x1f || cachedRaw[1] != 0x8b {
		t.Fatalf("expected Redis EPG XML cache stored as gzip, len=%d err=%v", len(cachedRaw), err)
	}
	plainXML, err := LiveSvc.BuildEpgXML()
	if err != nil || !strings.Contains(string(plainXML), "晚间新闻") {
		t.Fatalf("expected plain EPG XML decoded from gzip cache, err=%v xml=%s", err, string(plainXML))
	}

	// 4. 存在 EPG 目标但无可用频道列表时，refreshEpgOnce 不得把已有 EPG 索引覆写为空
	if err := db.Mdb.Create(&model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            model.LiveSourceKindM3U,
		URI:             "https://example.test/m3u",
		CustomEpgURL:    "https://example.test/epg.xml",
		Enabled:         true,
	}).Error; err != nil {
		t.Fatalf("seed source: %v", err)
	}
	DropLiveCache()
	prevCount := LiveSvc.GetEpgStats().ProgramCount
	if prevCount != 1 {
		t.Fatalf("expected 1 program before refresh, got %d", prevCount)
	}
	if _, err := LiveSvc.refreshEpgOnce(); err != nil {
		t.Fatalf("unexpected refreshEpgOnce error: %v", err)
	}
	if got := LiveSvc.GetEpgStats().ProgramCount; got != 1 {
		t.Fatalf("expected existing EPG index preserved when no channels returned, got %d", got)
	}
}

func TestDisableIPTVApi_ClearsChannelsAndToken(t *testing.T) {
	setupLiveTestEnv(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:-1 group-title=\"央视\",CCTV1\nhttp://stream.example/1.m3u8\n")
	}))
	defer srv.Close()

	_, _, _, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
		Enabled:         true,
		BaseURL:         srv.URL,
		ListPath:        "/m3u",
		AuthToken:       "tok-secret",
	})
	if err != nil {
		t.Fatalf("enable IPTV-API failed: %v", err)
	}

	disabled, warn, didSync, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
		Enabled: false,
		BaseURL: "",
	})
	if err != nil || warn != "" || didSync {
		t.Fatalf("disable failed: warn=%q didSync=%v err=%v", warn, didSync, err)
	}
	if disabled.ChannelCount != 0 || disabled.LastSyncAt != 0 || disabled.LastError != "" || disabled.AuthTokenConfigured {
		t.Fatalf("expected cleared state on empty baseURL disable, got %+v", disabled)
	}
	var cnt int64
	db.Mdb.Model(&model.LiveChannel{}).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected live_channels deleted on disable, got %d", cnt)
	}
}

func TestSaveIPTVApiConfig_PendingSyncOnLockContention(t *testing.T) {
	runCase := func(t *testing.T, useReset bool) {
		setupLiveTestEnv(t)

		var (
			blockOld atomic.Bool
			started  = make(chan struct{}, 1)
			release  = make(chan struct{})
		)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/old" && blockOld.Load() {
				select {
				case started <- struct{}{}:
				default:
				}
				<-release
			}
			stream := "http://stream.example/old.m3u8"
			if r.URL.Path == "/new" {
				stream = "http://stream.example/new.m3u8"
			}
			_, _ = fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1 group-title=\"央视\",CCTV1\n%s\n", stream)
		}))
		defer srv.Close()

		oldSrc := model.LiveSource{
			ManagedKey:   model.LiveManagedKeyIPTVApi,
			Name:         defaultIPTVApiName,
			Kind:         model.LiveSourceKindM3U,
			URI:          srv.URL + "/old",
			Enabled:      true,
			ChannelCount: 1,
			LastSyncAt:   time.Now().Unix(),
		}
		if err := db.Mdb.Create(&oldSrc).Error; err != nil {
			t.Fatalf("seed old source: %v", err)
		}
		ch := model.LiveChannel{
			SourceID:   oldSrc.ID,
			GroupName:  "央视",
			Name:       "手动名",
			NormName:   "手动名",
			StreamURL:  "http://stream.example/old.m3u8",
			Enabled:    true,
			Customized: true,
		}
		if err := db.Mdb.Create(&ch).Error; err != nil {
			t.Fatalf("seed old channel: %v", err)
		}

		blockOld.Store(true)
		done := make(chan struct{})
		go func() {
			defer close(done)
			if useReset {
				_, _, _ = LiveSvc.ResetChannelsCustomized(model.LiveChannelResetReq{IDs: []uint{ch.ID}})
			} else {
				_, _, _ = LiveSvc.syncManagedSourceAndEpg(&oldSrc)
			}
		}()

		<-started
		_, warn, didSync, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
			Enabled:  true,
			BaseURL:  srv.URL,
			ListPath: "/new",
		})
		if err != nil || didSync || warn == "" {
			close(release)
			<-done
			t.Fatalf("expected queued warning with didSync=false, got warn=%q didSync=%v err=%v", warn, didSync, err)
		}

		close(release)
		<-done

		var synced model.LiveChannel
		if err := db.Mdb.First(&synced).Error; err != nil {
			t.Fatalf("expected synced channel after lock release: %v", err)
		}
		if synced.StreamURL != "http://stream.example/new.m3u8" {
			t.Fatalf("unexpected synced stream url: %s", synced.StreamURL)
		}
	}

	t.Run("syncManagedSourceAndEpg", func(t *testing.T) { runCase(t, false) })
	t.Run("ResetChannelsCustomized", func(t *testing.T) { runCase(t, true) })
}

func TestResetChannelsCustomized_LockRollbackAndRestoreEnabled(t *testing.T) {
	setupLiveTestEnv(t)

	var failUpstream atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpstream.Load() {
			http.Error(w, "upstream down", http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:-1 group-title=\"央视\",CCTV1\nhttp://stream.example/1.m3u8\n")
	}))
	defer srv.Close()

	if _, _, _, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
		Enabled:         true,
		BaseURL:         srv.URL,
		ListPath:        "/m3u",
	}); err != nil {
		t.Fatalf("seed IPTV-API failed: %v", err)
	}

	var ch model.LiveChannel
	if err := db.Mdb.First(&ch).Error; err != nil {
		t.Fatalf("load channel: %v", err)
	}
	if _, err := LiveSvc.UpdateManageChannel(ch.ID, model.LiveChannelUpdateReq{
		Name:      "手动名",
		GroupName: "手动组",
		Sort:      ch.Sort,
		Enabled:   false,
	}); err != nil {
		t.Fatalf("UpdateManageChannel failed: %v", err)
	}

	// 1. 撞锁时不得提前清除 customized 或修改 enabled
	setLiveSyncStateForTest(true, false)
	affected, warn, err := LiveSvc.ResetChannelsCustomized(model.LiveChannelResetReq{IDs: []uint{ch.ID}})
	setLiveSyncStateForTest(false, false)
	if err != nil || affected != 0 || warn == "" {
		t.Fatalf("expected busy rejection, got affected=%d warn=%q err=%v", affected, warn, err)
	}
	db.Mdb.First(&ch, ch.ID)
	if !ch.Customized || ch.Enabled {
		t.Fatalf("expected customized=true and enabled=false unchanged on busy, got %+v", ch)
	}

	// 2. 上游失败时应回滚 customized 与原 enabled 状态
	failUpstream.Store(true)
	affected, warn, err = LiveSvc.ResetChannelsCustomized(model.LiveChannelResetReq{IDs: []uint{ch.ID}})
	if err != nil || affected != 0 || warn == "" {
		t.Fatalf("expected upstream failure warning, got affected=%d warn=%q err=%v", affected, warn, err)
	}
	db.Mdb.First(&ch, ch.ID)
	if !ch.Customized || ch.Enabled {
		t.Fatalf("expected rollback customized=true enabled=false on sync failure, got %+v", ch)
	}

	// 3. 上游正常时应恢复名称、分组与 customized=false，同时保留独立的 enabled=false 状态
	failUpstream.Store(false)
	affected, warn, err = LiveSvc.ResetChannelsCustomized(model.LiveChannelResetReq{IDs: []uint{ch.ID}})
	if err != nil || affected != 1 || warn != "" {
		t.Fatalf("expected reset success, got affected=%d warn=%q err=%v", affected, warn, err)
	}
	var restored model.LiveChannel
	if err := db.Mdb.First(&restored).Error; err != nil {
		t.Fatalf("load restored channel: %v", err)
	}
	if restored.Customized || restored.Enabled || restored.Name != "CCTV1" || restored.GroupName != "央视" {
		t.Fatalf("unexpected restored channel: %+v", restored)
	}
}

func TestRefreshEpgOnce_PreservesOldIndexWhenMatchedEmpty(t *testing.T) {
	setupLiveTestEnv(t)

	var emptyXML atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/m3u":
			_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:-1 tvg-id=\"cctv1\" tvg-name=\"CCTV1\" group-title=\"央视\",CCTV1\nhttp://stream.example/1.m3u8\n")
		case "/epg/epg.xml":
			if emptyXML.Load() {
				// 仅含 <channel> 骨架而无 <programme> 时也应保留旧索引
				_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><tv><channel id="cctv1"><display-name>CCTV1</display-name></channel></tv>`)
				return
			}
			now := time.Now().In(epgLocSH)
			start := now.Add(-10 * time.Minute).Format(epgTimeLayout)
			stop := now.Add(20 * time.Minute).Format(epgTimeLayout)
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><tv><channel id="cctv1"><display-name>CCTV1</display-name></channel><programme start="%s" stop="%s" channel="cctv1"><title>新闻联播</title></programme></tv>`, start, stop)
		}
	}))
	defer srv.Close()

	if _, _, _, err := LiveSvc.SaveIPTVApiConfig(model.LiveIPTVApiConfig{
		Enabled:         true,
		BaseURL:         srv.URL,
		ListPath:        "/m3u",
		EpgPath:         "/epg/epg.xml",
	}); err != nil {
		t.Fatalf("SaveIPTVApiConfig failed: %v", err)
	}
	if got := LiveSvc.GetEpgStats().ProgramCount; got != 1 {
		t.Fatalf("expected 1 EPG program initially, got %d", got)
	}

	emptyXML.Store(true)
	if _, err := LiveSvc.refreshEpgOnce(); err != nil {
		t.Fatalf("unexpected refreshEpgOnce error: %v", err)
	}
	if got := LiveSvc.GetEpgStats().ProgramCount; got != 1 {
		t.Fatalf("expected old EPG index preserved when upstream matched 0 programs, got %d", got)
	}
}

func setLiveSyncStateForTest(running, pending bool) {
	liveSyncStateMu.Lock()
	liveSyncRunning = running
	liveSyncPending = pending
	liveSyncStateMu.Unlock()
}

func TestLiveSyncLock_NoLostWakeupAndReleaseOnPanic(t *testing.T) {
	setupLiveTestEnv(t)
	setLiveSyncStateForTest(false, false)
	t.Cleanup(func() { setLiveSyncStateForTest(false, false) })

	// 1. 持锁期间并发登记 pending，释放后不得残留未消费的 pending 或锁未释放
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if acquireLiveSyncOrMarkPending() {
				LiveSvc.releaseLiveSyncLock()
			}
		}()
	}
	wg.Wait()

	liveSyncStateMu.Lock()
	running, pending := liveSyncRunning, liveSyncPending
	liveSyncStateMu.Unlock()
	if running || pending {
		t.Fatalf("expected running=false and pending=false after drain, got running=%v pending=%v", running, pending)
	}

	// 2. 持锁回调 panic 后，defer 仍应释放 liveSyncRunning 防止死锁
	if !tryAcquireLiveSync() {
		t.Fatal("expected tryAcquireLiveSync to succeed")
	}
	func() {
		defer func() { _ = recover() }()
		defer LiveSvc.releaseLiveSyncLock()
		panic("boom")
	}()
	if !tryAcquireLiveSync() {
		t.Fatal("expected tryAcquireLiveSync to succeed after panic recovery")
	}
	LiveSvc.releaseLiveSyncLock()
}
