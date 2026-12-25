package backup

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"server/internal/analytics"
	"server/internal/collect"
	"strings"
	"testing"
	"time"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/notify"
	"server/internal/repobase"
	"server/internal/sourcecatalog"
	"server/internal/tmdb"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"server/internal/banner"
	"server/internal/mapping"
)

func setupBackupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:backup_test_%d_%d?mode=memory&cache=shared", time.Now().UnixNano(), rand.Intn(100000))
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	if err := gdb.AutoMigrate(
		&model.SiteConfigRecord{},
		&model.FilmSource{},
		&model.PrimaryState{},
		&model.CrontabRecord{},
		&model.BannerSlot{},
		&model.BannerQuickConfig{},
		&model.FilmIndex{},
		&model.FilmSourcePlaylist{},
		&model.MappingRule{},
		&model.ProxyConfigRecord{},
		&model.TMDBConfigRecord{},
		&model.NotifyConfigRecord{},
		&model.TVBoxConfigRecord{},
		&model.AnalyticsConfigRecord{},
		&model.LiveSource{},
		&model.LiveChannel{},
	); err != nil {
		t.Fatalf("migrate schema: %v", err)
	}

	origMdb := db.Mdb
	db.Mdb = gdb
	sourcecatalog.InvalidatePrimarySourceCache()

	t.Cleanup(func() {
		sourcecatalog.InvalidatePrimarySourceCache()
		db.Mdb = origMdb
	})
	return gdb
}

func TestExportConfig_CompleteAndClean(t *testing.T) {
	setupBackupTestDB(t)

	// 1. 准备初始数据
	siteCfg := model.BasicConfig{
		SiteName: "测试站点",
		SiteURL:  "https://example.com",
		Tip: model.TipConfig{
			Enabled: true,
			Title:   "赞赏测试",
		},
		Notice: model.NoticeConfig{
			Enabled: true,
			Content: "开屏公告测试",
		},
	}
	if err := repobase.SaveSiteBasic(siteCfg); err != nil {
		t.Fatalf("save site basic: %v", err)
	}

	srcList := []model.FilmSource{
		{
			Id:     "src_1",
			Name:   "资源站A",
			Uri:    "https://api.source1.com/api.php/provide/vod",
			State:  true,
			Sort:   1,
			Cd:     24,
			Format: "json",
		},
	}
	if err := collect.ReplaceCollectSources(srcList); err != nil {
		t.Fatalf("replace collect sources: %v", err)
	}

	if err := banner.ReplaceAllBannerBackup(
		[]model.BannerSlot{
			{Id: "b1", SourceId: srcList[0].Id, Mid: 1001, Sort: 1, ImageMode: model.BannerImageFollow},
		},
		[]model.BannerQuickConfigBackup{
			{
				SourceId:        srcList[0].Id,
				Strategy:        "douban",
				Quotas:          []model.BannerQuickQuota{{CategoryID: 1, Count: 2}, {CategoryID: 2, Count: 1}},
				AutoSync:        true,
				AutoScrape:      true,
				FilterUnscraped: true,
			},
		},
	); err != nil {
		t.Fatalf("save banner slots and quick configs: %v", err)
	}

	proxyCfg := model.ProxyConfig{
		Enabled:  true,
		ProxyURL: "http://user:secret123@proxy.test:8080",
		Modules:  model.ProxyModuleScope{Spider: true, TMDB: true},
	}
	if err := repobase.SaveProxyConfig(proxyCfg); err != nil {
		t.Fatalf("save proxy config: %v", err)
	}

	tmdbCfg := model.TMDBConfig{
		Enabled: true,
		ApiKey:  "tmdb_api_key_secret",
	}
	if err := tmdb.SaveTMDBConfig(tmdbCfg); err != nil {
		t.Fatalf("save tmdb config: %v", err)
	}

	notifyCfg := model.NotifyConfig{
		Enabled:  true,
		BotToken: "123456:ABC-DEF-bot-token",
		ChatIDs:  []string{"-10012345678"},
	}
	if err := notify.SaveNotifyConfig(notifyCfg); err != nil {
		t.Fatalf("save notify config: %v", err)
	}
	analyticsCfg := model.AnalyticsConfig{
		Umami: model.UmamiConfig{
			Enabled:   true,
			WebsiteId: "site-uuid-backup",
			Host:      "https://cloud.umami.is",
		},
	}
	if err := analytics.SaveConfig(analyticsCfg); err != nil {
		t.Fatalf("save analytics config: %v", err)
	}

	rule := model.MappingRule{
		Group:     "Area",
		Raw:       "中国大陆",
		Target:    "大陆",
		MatchType: "exact",
		Remarks:   "地区转换",
	}
	if err := mapping.CreateMappingRule(&rule); err != nil {
		t.Fatalf("create mapping rule: %v", err)
	}

	if err := repobase.SaveTVBoxConfig("src_1", model.TVBoxConfig{
		FilterSources:   true,
		DirectSourceIDs: []string{"src_1"},
	}); err != nil {
		t.Fatalf("save tvbox: %v", err)
	}

	// 2. 执行导出
	backup, err := BackupSvc.ExportConfig()
	if err != nil {
		t.Fatal(err)
	}

	// 3. 校验导出结果
	if backup.Version != model.ConfigBackupVersion {
		t.Fatalf("expected backup version %d, got %d", model.ConfigBackupVersion, backup.Version)
	}
	if backup.Site == nil || backup.Site.SiteName != "测试站点" {
		t.Fatalf("site config export mismatch: %+v", backup.Site)
	}
	if len(backup.FilmSources) != 1 || backup.FilmSources[0].Id != "src_1" {
		t.Fatalf("film sources export mismatch: %+v", backup.FilmSources)
	}
	if len(backup.BannerSlots) != 1 || backup.BannerSlots[0].Mid != 1001 || backup.BannerSlots[0].SourceId != srcList[0].Id {
		t.Fatalf("banner slots export mismatch: %+v", backup.BannerSlots)
	}
	if len(backup.BannerQuickConfigs) != 1 ||
		backup.BannerQuickConfigs[0].SourceId != srcList[0].Id ||
		backup.BannerQuickConfigs[0].Strategy != "douban" ||
		!backup.BannerQuickConfigs[0].AutoSync ||
		!backup.BannerQuickConfigs[0].AutoScrape ||
		!backup.BannerQuickConfigs[0].FilterUnscraped ||
		len(backup.BannerQuickConfigs[0].Quotas) != 2 {
		t.Fatalf("banner quick configs export mismatch: %+v", backup.BannerQuickConfigs)
	}
	if backup.Banners != nil {
		t.Fatalf("legacy banners should not be exported: %+v", backup.Banners)
	}
	// 旧版废弃字段 bannerConfig 不能再出现。
	raw, err := json.Marshal(backup)
	if err != nil {
		t.Fatalf("marshal backup: %v", err)
	}
	if strings.Contains(string(raw), "bannerConfig") {
		t.Fatalf("backup export should not contain bannerConfig: %s", raw)
	}
	// 验证敏感凭据在灾备导出中完整保留
	if backup.Proxy == nil || backup.Proxy.ProxyURL != "http://user:secret123@proxy.test:8080" {
		t.Fatalf("proxy config raw url should be retained for migration: %+v", backup.Proxy)
	}
	if backup.TMDB == nil || backup.TMDB.ApiKey != "tmdb_api_key_secret" {
		t.Fatalf("tmdb raw api key should be retained for migration: %+v", backup.TMDB)
	}
	if backup.Notify == nil || backup.Notify.BotToken != "123456:ABC-DEF-bot-token" {
		t.Fatalf("notify bot token should be retained for migration: %+v", backup.Notify)
	}
	if len(backup.TVBoxConfigs) != 1 || backup.TVBoxConfigs[0].SourceID != "src_1" || !backup.TVBoxConfigs[0].FilterSources || len(backup.TVBoxConfigs[0].DirectSourceIDs) != 1 || backup.TVBoxConfigs[0].DirectSourceIDs[0] != "src_1" {
		t.Fatalf("tvbox configs export mismatch: %+v", backup.TVBoxConfigs)
	}
	if len(backup.MappingRules) != 1 || backup.MappingRules[0].Raw != "中国大陆" {
		t.Fatalf("mapping rules export mismatch: %+v", backup.MappingRules)
	}
	if backup.Analytics == nil || !backup.Analytics.Umami.Enabled || backup.Analytics.Umami.WebsiteId != "site-uuid-backup" {
		t.Fatalf("analytics export mismatch: %+v", backup.Analytics)
	}
}

func TestImportConfig_LegacyBannersGoToSites(t *testing.T) {
	gdb := setupBackupTestDB(t)
	if err := collect.ReplaceCollectSources([]model.FilmSource{
		{Id: "srcA", Name: "A", Uri: "http://a.test", State: true, Sort: 1},
		{Id: "srcB", Name: "B", Uri: "http://b.test", State: true, Sort: 2},
	}); err != nil {
		t.Fatal(err)
	}
	gdb.Create(&model.FilmIndex{FilmIndexIdentity: model.FilmIndexIdentity{Mid: 2001, FirstSourceId: "srcB"}})
	gdb.Create(&model.FilmSourcePlaylist{Mid: 2001, SourceId: "srcA", LineKind: model.LineKindPlay})
	gdb.Create(&model.FilmIndex{FilmIndexIdentity: model.FilmIndexIdentity{Mid: 2002, FirstSourceId: "srcB"}})

	// 旧版本备份：全局 banners，带 bannerConfig 和 isPinned/source。新字段之外的内容忽略。
	legacy := `{
		"version": 1,
		"exportedAt": "2026-11-01T00:00:00+08:00",
		"filmSources": [],
		"mappingRules": [],
		"banners": [
			{"id": "imp_b1", "mid": 2001, "name": "首选站有线路", "sort": 1, "isPinned": true, "source": "auto"},
			{"id": "imp_b2", "mid": 2002, "name": "只属于 B", "sort": 2, "isCustomPic": true, "picture": "http://c.jpg"},
			{"id": "imp_b3", "mid": 9999, "name": "影片已删", "sort": 3}
		],
		"bannerConfig": {"strategy": "score_random", "autoTMDB": true, "quotas": [{"categoryId": 3, "count": 1}]}
	}`
	var backup model.ConfigBackup
	if err := json.Unmarshal([]byte(legacy), &backup); err != nil {
		t.Fatalf("decode legacy backup: %v", err)
	}
	req := model.ConfigBackupImportRequest{Modules: model.ConfigBackupModules{Banners: true}, Backup: backup}
	if err := BackupSvc.ImportConfig(req); err != nil {
		t.Fatalf("import config failed: %v", err)
	}
	slots, err := banner.ListAllBannerSlots()
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 2 {
		t.Fatalf("want 2 slots (missing film dropped), got %+v", slots)
	}
	bySource := map[string]model.BannerSlot{}
	for _, s := range slots {
		bySource[s.SourceId] = s
	}
	if bySource["srcA"].Mid != 2001 || bySource["srcB"].Mid != 2002 {
		t.Fatalf("legacy rows assigned to wrong sites: %+v", slots)
	}
	if bySource["srcB"].ImageMode != model.BannerImageCustom || bySource["srcB"].PosterOverride != "http://c.jpg" {
		t.Fatalf("custom picture not kept: %+v", bySource["srcB"])
	}
	if db.Mdb.Migrator().HasTable("banner_config") {
		t.Fatalf("banner_config table should not be created")
	}
}

func TestImportConfig_BannerSlotsRoundTrip(t *testing.T) {
	setupBackupTestDB(t)
	if err := collect.ReplaceCollectSources([]model.FilmSource{{Id: "srcA", Name: "A", Uri: "http://a.test", State: true, Sort: 1}}); err != nil {
		t.Fatal(err)
	}
	for _, mid := range []int64{1, 2, 3, 4} {
		if err := db.Mdb.Create(&model.FilmIndex{FilmIndexIdentity: model.FilmIndexIdentity{Mid: mid, FirstSourceId: "srcA"}}).Error; err != nil {
			t.Fatal(err)
		}
	}
	backup := model.ConfigBackup{
		Version: model.ConfigBackupVersion,
		BannerSlots: []model.BannerSlot{
			{Id: "s2", SourceId: "srcA", Mid: 2, Sort: 5, ImageMode: model.BannerImageCustom, PosterOverride: "http://p.jpg"},
			{Id: "s1", SourceId: "srcA", Mid: 1, Sort: 1, ImageMode: "pinned", PosterOverride: "http://x.jpg"},
			{Id: "gone", SourceId: "removed", Mid: 3, Sort: 1},
			{Id: "nofilm", SourceId: "srcA", Mid: 404, Sort: 2},
			// id 和 s1 重复、覆盖值非法：重新生成 id，只丢弃非法字段，不让整个导入失败。
			{Id: "s1", SourceId: "srcA", Mid: 4, Sort: 9, ImageMode: model.BannerImageCustom,
				PosterOverride: "http://" + strings.Repeat("x", 600), BackdropOverride: "http://b.jpg",
				ScoreOverride: 42, YearOverride: -1, BlurbOverride: "简介"},
		},
	}
	req := model.ConfigBackupImportRequest{Modules: model.ConfigBackupModules{Banners: true}, Backup: backup}
	if err := BackupSvc.ImportConfig(req); err != nil {
		t.Fatalf("import: %v", err)
	}
	slots, _ := banner.ListBannerSlots("srcA")
	if len(slots) != 3 || slots[0].Id != "s1" || slots[0].Sort != 1 || slots[1].Sort != 2 || slots[2].Sort != 3 {
		t.Fatalf("slots mismatch: %+v", slots)
	}
	if slots[0].ImageMode != model.BannerImageFollow || slots[0].PosterOverride != "" {
		t.Fatalf("unknown image mode should fall back to follow: %+v", slots[0])
	}
	bad := slots[2]
	if bad.Mid != 4 || bad.Id == "s1" || bad.Id == "" {
		t.Fatalf("duplicate id should be regenerated: %+v", bad)
	}
	if bad.PosterOverride != "" || bad.BackdropOverride != "http://b.jpg" || bad.ScoreOverride != 0 || bad.YearOverride != 0 || bad.BlurbOverride != "简介" {
		t.Fatalf("invalid overrides should be dropped field by field: %+v", bad)
	}
	if all, _ := banner.ListAllBannerSlots(); len(all) != 3 {
		t.Fatalf("slots of unknown sites or missing films should be dropped: %+v", all)
	}
}

func TestImportConfig_BannerQuickConfigsRoundTrip(t *testing.T) {
	setupBackupTestDB(t)
	if err := collect.ReplaceCollectSources([]model.FilmSource{
		{Id: "srcA", Name: "A", Uri: "http://a.test", State: true, Sort: 1},
	}); err != nil {
		t.Fatal(err)
	}
	// 预先存在旧站点配置，导入不含新配置的备份应清理掉旧配置。
	if err := banner.ReplaceAllBannerBackup(nil, []model.BannerQuickConfigBackup{
		{SourceId: "srcA", Strategy: "hot", Quotas: []model.BannerQuickQuota{{CategoryID: 1, Count: 1}}, AutoSync: true},
	}); err != nil {
		t.Fatal(err)
	}

	backup := model.ConfigBackup{
		Version:     model.ConfigBackupVersion,
		BannerSlots: []model.BannerSlot{},
		BannerQuickConfigs: []model.BannerQuickConfigBackup{
			{
				SourceId: "srcA",
				Strategy: "score",
				Quotas: []model.BannerQuickQuota{
					{CategoryID: 1, Count: 99}, // 超上限应截断为 MaxBannerQuota
					{CategoryID: 1, Count: 2},  // 重复分类应忽略
					{CategoryID: 0, Count: 2},  // 非法分类应忽略
					{CategoryID: 2, Count: 0},  // 数量为 0 应忽略
				},
				AutoSync:        true,
				AutoScrape:      true,
				FilterUnscraped: true,
			},
			{
				SourceId: "missing_src",
				Strategy: "hot",
				Quotas:   []model.BannerQuickQuota{{CategoryID: 1, Count: 1}},
				AutoSync:        true,
				AutoScrape:      true,
				FilterUnscraped: true,
			},
		},
	}
	req := model.ConfigBackupImportRequest{Modules: model.ConfigBackupModules{Banners: true}, Backup: backup}
	if err := BackupSvc.ImportConfig(req); err != nil {
		t.Fatalf("import quick configs: %v", err)
	}
	got, err := banner.ListAllBannerQuickConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].SourceId != "srcA" || got[0].Strategy != "score" || !got[0].AutoSync || !got[0].AutoScrape || !got[0].FilterUnscraped {
		t.Fatalf("unexpected imported quick configs: %+v", got)
	}
	if len(got[0].Quotas) != 1 || got[0].Quotas[0].CategoryID != 1 || got[0].Quotas[0].Count != banner.MaxBannerQuota {
		t.Fatalf("unexpected imported quotas: %+v", got[0].Quotas)
	}
}

func TestImportConfig_RejectsMissingPayloadBeforeWrite(t *testing.T) {
	setupBackupTestDB(t)

	// 初始先写一个网站配置
	initialSite := model.BasicConfig{SiteName: "初始站点"}
	if err := repobase.SaveSiteBasic(initialSite); err != nil {
		t.Fatal(err)
	}

	// 构造一个备份包：声明要导入 Site 和 FilmSources，但 FilmSources 字段为 nil
	req := model.ConfigBackupImportRequest{
		Modules: model.ConfigBackupModules{
			Site:        true,
			FilmSources: true,
		},
		Backup: model.ConfigBackup{
			Version:     model.ConfigBackupVersion,
			Site:        &model.BasicConfig{SiteName: "试图覆盖的新站点"},
			FilmSources: nil, // 缺失
		},
	}

	err := BackupSvc.ImportConfig(req)
	if err == nil {
		t.Fatal("expected error on missing FilmSources payload, got nil")
	}
	if err.Error() != "备份中缺少采集站" {
		t.Fatalf("unexpected error: %v", err)
	}

	// 验证库里的网站配置完全未被动过，没有发生部分导入
	savedSite, err := repobase.GetSiteBasic()
	if err != nil {
		t.Fatal(err)
	}
	if savedSite.SiteName != "初始站点" {
		t.Fatalf("site config should not be touched when validation fails, got %q", savedSite.SiteName)
	}
}

func TestExportAndImportConfig_EmptyTVBoxConfigsRoundTrip(t *testing.T) {
	setupBackupTestDB(t)
	if err := collect.ReplaceCollectSources([]model.FilmSource{
		{Id: "src_1", Name: "站1", Uri: "http://s1.test", State: true, Sort: 1},
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 无 TVBox 配置时导出 JSON 必须包含 "tvboxConfigs":[]
	exported, err := BackupSvc.ExportConfig()
	if err != nil {
		t.Fatalf("ExportConfig: %v", err)
	}
	raw, err := json.Marshal(exported)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"tvboxConfigs":[]`) {
		t.Fatalf("empty tvboxConfigs should be serialized explicitly, got: %s", raw)
	}

	// 2. 先保存一条自定义配置，再导入上述空配置备份，应恢复为空
	if err := repobase.SaveTVBoxConfig("src_1", model.TVBoxConfig{
		FilterSources: true,
	}); err != nil {
		t.Fatalf("SaveTVBoxConfig: %v", err)
	}
	var decoded model.ConfigBackup
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if err := BackupSvc.ImportConfig(model.ConfigBackupImportRequest{
		Modules: model.ConfigBackupModules{TVBox: true},
		Backup:  decoded,
	}); err != nil {
		t.Fatalf("ImportConfig empty tvboxConfigs: %v", err)
	}
	all, err := repobase.ListAllTVBoxConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 0 {
		t.Fatalf("expected tvbox configs cleared after importing empty array, got %+v", all)
	}

	// 3. 旧版不含 tvboxConfigs 字段的 JSON 导入 TVBox 模块仍应报错
	var legacy model.ConfigBackup
	if err := json.Unmarshal([]byte(`{"version":1}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if err := BackupSvc.ImportConfig(model.ConfigBackupImportRequest{
		Modules: model.ConfigBackupModules{TVBox: true},
		Backup:  legacy,
	}); err == nil {
		t.Fatalf("expected error when tvboxConfigs field is missing")
	}
}

func TestImportConfig_FiltersUnknownTVBoxSourcesAndRefs(t *testing.T) {
	setupBackupTestDB(t)
	if err := collect.ReplaceCollectSources([]model.FilmSource{
		{Id: "src_a", Name: "A", Uri: "http://a.test", State: true, Sort: 1},
		{Id: "src_b", Name: "B", Uri: "http://b.test", State: true, Sort: 2},
	}); err != nil {
		t.Fatal(err)
	}

	req := model.ConfigBackupImportRequest{
		Modules: model.ConfigBackupModules{TVBox: true},
		Backup: model.ConfigBackup{
			Version: model.ConfigBackupVersion,
			TVBoxConfigs: []model.TVBoxConfig{
				{
					SourceID:         "src_a",
					FilterSources:    true,
					AllowedSourceIDs: []string{"src_b", "src_gone"},
					DirectSourceIDs:  []string{"src_gone", "src_a"},
				},
				{
					SourceID:        "src_gone",
					DirectSourceIDs: []string{"src_a"},
				},
			},
		},
	}
	if err := BackupSvc.ImportConfig(req); err != nil {
		t.Fatalf("ImportConfig: %v", err)
	}

	got, err := repobase.ListAllTVBoxConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].SourceID != "src_a" {
		t.Fatalf("expected only src_a config kept, got %+v", got)
	}
	if len(got[0].AllowedSourceIDs) != 1 || got[0].AllowedSourceIDs[0] != "src_b" {
		t.Fatalf("expected invalid allowedSourceIds pruned, got %+v", got[0].AllowedSourceIDs)
	}
	if len(got[0].DirectSourceIDs) != 1 || got[0].DirectSourceIDs[0] != "src_a" {
		t.Fatalf("expected invalid directSourceIds pruned, got %+v", got[0].DirectSourceIDs)
	}
}
