package bootstrap

import (
	"log"
	"time"

	"server/internal/config"
	filmcache "server/internal/film/cache"
	"server/internal/infra/db"
)

// startupDerivedExactKeys 重启时必须清理的精确派生缓存键（真源在 MySQL 或外网）。
var startupDerivedExactKeys = []string{
	config.CategoryTreeKey,
	config.ActiveCategoryTreeKey,
	config.TVBoxConfigCacheKey,
	config.LiveChannelsCacheKey,
	config.LiveEpgIndexCacheKey,
	config.LiveEpgXMLCacheKey,
	config.DailyUpdatesCatCacheKey,
	config.LatestReleaseCacheKey,
	config.LatestReleasePreCacheKey,
}

// startupDerivedPatterns 重启时必须清理的派生缓存键前缀。
// 严格保留：用户会话(User:Token*)、邮箱验证码与限流(ecohub:email_*)、
// 外部热榜(Home:HotCharts:*)、TG 轮询游标与翻页会话(Notify:Batch:offset/session)、
// 快照版本与运维断点(Snapshot:ActiveVersion/Film:PlayInfoGen/Film:Orphan:Cursor/CleanOrphan:*)。
var startupDerivedPatterns = []string{
	config.DanmakuCachePrefix + ":*",
	config.DanmakuSearchCachePrefix + ":*",
	config.IndexPageCacheKey + ":*",
	config.DailyUpdatesCachePrefix + ":*",
	config.FilmPlayInfoKey + ":*",
	config.FilmHotKeywordsKey + ":*",
	config.FilmCategoryCachePrefix + ":*",
	config.FilmCategoryPageCachePrefix + ":*",
	config.FilmHotCachePrefix + ":*",
	config.FilmHotPoolCachePrefix + ":*",
	config.FilmSortCachePrefix + ":*",
	config.FilmClassifyCacheKey + ":*",
	config.FilmFilterOptionKey + ":*",
	config.FilmRelatePrefix + ":*",
	config.FilmSearchCachePrefix + ":*",
	config.CrossSearchCachePrefix + ":*",
	config.FilmSearchTagsKey + ":*",
	config.TVBoxConfigCacheKey + ":*",
	config.TVBoxNetworkConfigCacheKey + ":*",
	config.TVBoxList + ":*",
	config.ProvideListKey + ":*",
	config.RedisKeyPrefix + ":Config:*",
	config.NotifyBatchCachePrefix + ":pg:*",
}

// ClearStartupDerivedCaches 在服务启动开放流量前清理全部可重建派生缓存，
// 避免算法/结构迭代后残留脏缓存，不再依赖手工递增 v7/v8 键版本。
func ClearStartupDerivedCaches() {
	if db.Rdb == nil {
		return
	}
	start := time.Now()
	if err := db.Rdb.Unlink(db.Cxt, startupDerivedExactKeys...).Err(); err != nil {
		log.Printf("[Init] 启动清理精确派生缓存失败: %v", err)
	}
	filmcache.ClearPatterns(startupDerivedPatterns...)
	filmcache.BumpSearchTagsVersion()
	log.Printf("[Init] 启动派生缓存清理完成 cost=%s", time.Since(start))
}
