package bootstrap

import (
	"testing"

	"server/internal/config"
	"server/internal/infra/db"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestClearStartupDerivedCaches_ClearsDerivedAndPreservesState(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mr.Close)

	origRdb := db.Rdb
	db.Rdb = redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = db.Rdb.Close()
		db.Rdb = origRdb
	})

	derivedKeys := []string{
		config.CategoryTreeKey,
		config.ActiveCategoryTreeKey,
		config.TVBoxConfigCacheKey,
		config.LiveChannelsCacheKey,
		config.LiveEpgIndexCacheKey,
		config.LiveEpgXMLCacheKey,
		config.DailyUpdatesCatCacheKey,
		config.LatestReleaseCacheKey,
		config.LatestReleasePreCacheKey,
		config.DanmakuCachePrefix + ":v8:api:test:1",
		config.DanmakuCachePrefix + ":api:test:1",
		config.DanmakuSearchCachePrefix + ":api:神话",
		config.IndexPageCacheKey + ":v1:src_1:home:v2",
		config.IndexPageCacheKey + ":v1:src_1:home",
		config.DailyUpdatesCachePrefix + ":p1",
		config.FilmPlayInfoKey + ":1247123",
		config.FilmHotKeywordsKey + ":v1",
		config.FilmCategoryCachePrefix + ":v1:1",
		config.FilmCategoryPageCachePrefix + ":v1:1",
		config.FilmHotCachePrefix + ":v1:1",
		config.FilmHotPoolCachePrefix + ":v1:1",
		config.FilmSortCachePrefix + ":v1:1",
		config.FilmClassifyCacheKey + ":v1:1",
		config.FilmFilterOptionKey + ":v1:1",
		config.FilmRelateCandCachePrefix + ":1247123",
		config.FilmRelateVOCachePrefix + ":1247123",
		config.FilmSearchCachePrefix + ":v1:神话",
		config.CrossSearchCachePrefix + ":src1:v1:abc",
		config.FilmSearchTagsKey + ":v1:1",
		config.TVBoxConfigCacheKey + ":src1",
		config.TVBoxNetworkConfigCacheKey + ":src1",
		config.TVBoxList + ":v1:1",
		config.ProvideListKey + ":v1:1",
		config.SiteConfigBasic,
		config.TMDBConfigKey,
		config.NotifyBatchCachePrefix + ":pg:abc123",
	}

	preservedKeys := []string{
		// 第 2 类：外部热榜兜底
		"EcoHub:Home:HotCharts:Raw:v1",
		"EcoHub:Home:HotCharts:LastGood:v1",
		// 第 3 类：登录会话、邮箱验证码与限流、TG 轮询与翻页会话、运维断点与世代号
		"EcoHub:User:Token:10000:sessions",
		"EcoHub:User:TokenGen:10000",
		"ecohub:email_code:test@example.com",
		"ecohub:email_cd:test@example.com",
		"ecohub:email_ip:127.0.0.1",
		config.NotifyBatchCachePrefix + ":offset:abcdef01",
		config.NotifyBatchCachePrefix + ":session_xyz",
		config.SnapshotActiveVersionKey,
		config.FilmPlayInfoGenKey,
		config.OrphanCleanCursorKey,
		config.MasterSwitchProtectKey,
		config.CategoryVersionKey,
		config.RuleVersionKey,
		config.SearchCacheVersionKey,
	}

	for _, k := range derivedKeys {
		if err := mr.Set(k, "1"); err != nil {
			t.Fatalf("seed derived %s: %v", k, err)
		}
	}
	for _, k := range preservedKeys {
		if err := mr.Set(k, "keep"); err != nil {
			t.Fatalf("seed preserved %s: %v", k, err)
		}
	}

	ClearStartupDerivedCaches()

	for _, k := range derivedKeys {
		if mr.Exists(k) {
			t.Fatalf("expected derived cache key %q to be cleared on startup", k)
		}
	}
	for _, k := range preservedKeys {
		got, err := mr.Get(k)
		if err != nil || got != "keep" {
			t.Fatalf("expected state/hotchart key %q to be preserved, got %q err=%v", k, got, err)
		}
	}
	if !mr.Exists(config.SearchTagsVersionKey) {
		t.Fatalf("expected SearchTagsVersionKey to be populated after cleanup")
	}
}
