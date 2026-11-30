package banner

import (
	"context"
	"strings"
	"sync"
	"time"

	"server/internal/infra/syslog"
	"server/internal/model"
	"server/internal/sourcecatalog"
	"server/internal/tmdb"
)

const (
	bannerTMDBMissCooldown = 6 * time.Hour
	bannerTMDBItemTimeout  = 15 * time.Second
	bannerTMDBBatchTimeout = 2 * time.Minute
)

type bannerTMDBEnrichJob struct {
	sourceID string
	mids     []int64
}

type bannerTMDBStats struct {
	Total   int
	Scraped int
	Linked  int
	Skipped int
	Miss    int
	Failed  int
}

var (
	bannerTMDBMu        sync.Mutex
	bannerTMDBRunning   bool
	bannerTMDBQueue     []bannerTMDBEnrichJob
	bannerTMDBMissUntil = make(map[int64]time.Time)
)

// scheduleBannerTMDBEnrich 在轮播排片落库后按需异步补全未刮削影片的 TMDB 元数据，不阻塞排片与采集主流程。
func scheduleBannerTMDBEnrich(sourceID string, slots []model.BannerSlot) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" || len(slots) == 0 {
		return
	}
	if !isGlobalTMDBReady() {
		return
	}
	mids := extractUnscrapedBannerMIDs(slots)
	if len(mids) == 0 {
		return
	}

	bannerTMDBMu.Lock()
	enqueueBannerTMDBJobLocked(sourceID, mids)
	alreadyRunning := bannerTMDBRunning
	if !alreadyRunning {
		bannerTMDBRunning = true
	}
	bannerTMDBMu.Unlock()

	publishBannerProgress(BannerTaskProgress{
		SourceId: sourceID,
		Phase:    "scraping",
		Total:    len(mids),
		Current:  0,
	})
	if !alreadyRunning {
		go runBannerTMDBWorker()
	}
}

// triggerBannerTMDBEnrichIfEnabled 读取站点已保存配置，非手动排片且开启自动刮削开关时触发异步 TMDB 补全。
func triggerBannerTMDBEnrichIfEnabled(ctx context.Context, sourceID string, slots []model.BannerSlot) {
	if len(slots) == 0 || !isGlobalTMDBReady() {
		return
	}
	cfg, err := GetBannerQuickConfig(ctx, sourceID)
	if err != nil || cfg == nil || cfg.ManualMode || !cfg.AutoScrape {
		return
	}
	scheduleBannerTMDBEnrich(sourceID, slots)
}

// cancelBannerTMDBEnrich 移除指定站点尚未开始的后台 TMDB 刮削队列任务。
func cancelBannerTMDBEnrich(sourceID string) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return
	}
	bannerTMDBMu.Lock()
	defer bannerTMDBMu.Unlock()
	if len(bannerTMDBQueue) == 0 {
		return
	}
	filtered := bannerTMDBQueue[:0]
	for _, job := range bannerTMDBQueue {
		if job.sourceID != sourceID {
			filtered = append(filtered, job)
		}
	}
	bannerTMDBQueue = filtered
}

func isBannerAutoScrapeActive(ctx context.Context, sourceID string) bool {
	if sourceID == "" || sourcecatalog.IsSourceDeleting(sourceID) || !isGlobalTMDBReady() {
		return false
	}
	cfg, err := GetBannerQuickConfig(ctx, sourceID)
	return err == nil && cfg != nil && !cfg.ManualMode && cfg.AutoScrape
}

func enqueueBannerTMDBJobLocked(sourceID string, mids []int64) {
	for i := range bannerTMDBQueue {
		if bannerTMDBQueue[i].sourceID == sourceID {
			bannerTMDBQueue[i].mids = mergeUniqueMIDs(bannerTMDBQueue[i].mids, mids)
			return
		}
	}
	copied := make([]int64, len(mids))
	copy(copied, mids)
	bannerTMDBQueue = append(bannerTMDBQueue, bannerTMDBEnrichJob{
		sourceID: sourceID,
		mids:     copied,
	})
}

func mergeUniqueMIDs(base, extra []int64) []int64 {
	seen := make(map[int64]struct{}, len(base)+len(extra))
	out := make([]int64, 0, len(base)+len(extra))
	for _, m := range base {
		if m > 0 {
			seen[m] = struct{}{}
			out = append(out, m)
		}
	}
	for _, m := range extra {
		if m > 0 {
			if _, ok := seen[m]; !ok {
				seen[m] = struct{}{}
				out = append(out, m)
			}
		}
	}
	return out
}

func runBannerTMDBWorker() {
	defer func() {
		if r := recover(); r != nil {
			syslog.Errorf("[Banner][TMDB] 轮播自动刮削后台任务发生异常: %v", r)
		}
		bannerTMDBMu.Lock()
		bannerTMDBRunning = false
		hasMore := len(bannerTMDBQueue) > 0
		if hasMore {
			bannerTMDBRunning = true
		}
		bannerTMDBMu.Unlock()
		if hasMore {
			go runBannerTMDBWorker()
		}
	}()

	for {
		bannerTMDBMu.Lock()
		if len(bannerTMDBQueue) == 0 {
			bannerTMDBMu.Unlock()
			return
		}
		job := bannerTMDBQueue[0]
		bannerTMDBQueue = bannerTMDBQueue[1:]
		bannerTMDBMu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), bannerTMDBBatchTimeout)
		enrichBannerSlotsTMDB(ctx, job.sourceID, job.mids)
		cancel()
	}
}

func enrichBannerSlotsTMDB(ctx context.Context, sourceID string, mids []int64) bannerTMDBStats {
	var stats bannerTMDBStats
	sourceID = strings.TrimSpace(sourceID)
	settled := false
	defer func() {
		if !settled && sourceID != "" && !hasQueuedBannerTMDBJob(sourceID) {
			clearBannerProgress(sourceID)
		}
	}()
	if sourceID == "" || len(mids) == 0 || sourcecatalog.IsSourceDeleting(sourceID) {
		return stats
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if !isBannerAutoScrapeActive(ctx, sourceID) {
		return stats
	}

	// 只处理当前仍挂在该站轮播且尚未关联 tmdb_id 的影片。
	activeSlots, err := ListBannerSlotsCtx(ctx, sourceID)
	if err != nil {
		syslog.Warnf("[Banner][TMDB] 读取当前轮播槽位失败，跳过补全 source=%s: %v", sourceID, err)
		return stats
	}
	needSet := make(map[int64]struct{}, len(mids))
	for _, m := range mids {
		if m > 0 {
			needSet[m] = struct{}{}
		}
	}
	targets := make([]int64, 0, len(activeSlots))
	for _, slot := range activeSlots {
		if _, ok := needSet[slot.Mid]; !ok || slot.TmdbID > 0 || slot.ImageMode == model.BannerImageCustom {
			continue
		}
		delete(needSet, slot.Mid)
		targets = append(targets, slot.Mid)
	}
	if len(targets) == 0 {
		settled = true
		if !hasQueuedBannerTMDBJob(sourceID) {
			publishBannerProgress(BannerTaskProgress{SourceId: sourceID, Phase: "done"})
		}
		return stats
	}

	stats.Total = len(targets)
	now := time.Now()
	scrapedMap := tmdb.LoadScrapedTMDBMids(ctx, targets)
	pending := make([]int64, 0, len(targets))
	for _, mid := range targets {
		if tid := scrapedMap[mid]; tid > 0 {
			if _, updErr := UpdateBannerSlotTMDBID(ctx, sourceID, mid, tid); updErr != nil {
				stats.Failed++
				syslog.Warnf("[Banner][TMDB] 回填轮播已有 TMDB 关联失败 source=%s mid=%d tmdbId=%d: %v", sourceID, mid, tid, updErr)
			} else {
				stats.Linked++
			}
			continue
		}
		if isBannerTMDBInCooldown(mid, now) {
			stats.Skipped++
			continue
		}
		pending = append(pending, mid)
	}

	if len(pending) > 0 {
		syslog.Infof("[Banner][TMDB] 开始自动补全轮播 TMDB 刮削 source=%s pending=%d", sourceID, len(pending))
		publishBannerScrapeProgress(sourceID, "scraping", stats)
	}

	for i, mid := range pending {
		if !isBannerAutoScrapeActive(ctx, sourceID) {
			return stats
		}
		if ctx.Err() != nil {
			stats.Skipped += len(pending) - i
			publishBannerScrapeProgress(sourceID, "scraping", stats)
			break
		}
		itemCtx, cancel := context.WithTimeout(ctx, bannerTMDBItemTimeout)
		outcome, scrapeErr := tmdb.TMDBSvc.AutoScrapeFilmIfUnscraped(itemCtx, mid)
		cancel()
		if !isBannerAutoScrapeActive(ctx, sourceID) {
			return stats
		}
		if scrapeErr != nil {
			stats.Failed++
			syslog.Warnf("[Banner][TMDB] 轮播自动刮削失败 source=%s mid=%d: %v", sourceID, mid, scrapeErr)
			publishBannerScrapeProgress(sourceID, "scraping", stats)
			continue
		}
		switch {
		case outcome.Scraped && outcome.TmdbID > 0:
			stats.Scraped++
			if _, updErr := UpdateBannerSlotTMDBID(ctx, sourceID, mid, outcome.TmdbID); updErr != nil {
				syslog.Warnf("[Banner][TMDB] 回填轮播 TMDB 标识失败 source=%s mid=%d tmdbId=%d: %v", sourceID, mid, outcome.TmdbID, updErr)
			}
		case outcome.AlreadyScraped && outcome.TmdbID > 0:
			stats.Linked++
			_, _ = UpdateBannerSlotTMDBID(ctx, sourceID, mid, outcome.TmdbID)
		case outcome.HasCustomImage:
			stats.Skipped++
		default:
			stats.Miss++
			markBannerTMDBCooldown(mid, time.Now())
		}
		publishBannerScrapeProgress(sourceID, "scraping", stats)
	}

	if !isBannerAutoScrapeActive(ctx, sourceID) {
		return stats
	}
	if stats.Scraped > 0 || stats.Linked > 0 || stats.Miss > 0 || stats.Failed > 0 {
		syslog.Infof("[Banner][TMDB] 轮播自动刮削补全完成 source=%s total=%d scraped=%d linked=%d skipped=%d miss=%d failed=%d",
			sourceID, stats.Total, stats.Scraped, stats.Linked, stats.Skipped, stats.Miss, stats.Failed)
	}
	settled = true
	if !hasQueuedBannerTMDBJob(sourceID) {
		publishBannerScrapeProgress(sourceID, "done", stats)
	}
	return stats
}

func hasQueuedBannerTMDBJob(sourceID string) bool {
	bannerTMDBMu.Lock()
	defer bannerTMDBMu.Unlock()
	for i := range bannerTMDBQueue {
		if bannerTMDBQueue[i].sourceID == sourceID {
			return true
		}
	}
	return false
}

func isBannerTMDBInCooldown(mid int64, now time.Time) bool {
	bannerTMDBMu.Lock()
	defer bannerTMDBMu.Unlock()
	until, ok := bannerTMDBMissUntil[mid]
	if !ok {
		return false
	}
	if !now.Before(until) {
		delete(bannerTMDBMissUntil, mid)
		return false
	}
	return true
}

func markBannerTMDBCooldown(mid int64, now time.Time) {
	bannerTMDBMu.Lock()
	defer bannerTMDBMu.Unlock()
	if len(bannerTMDBMissUntil) > 500 {
		for k, until := range bannerTMDBMissUntil {
			if !now.Before(until) {
				delete(bannerTMDBMissUntil, k)
			}
		}
	}
	bannerTMDBMissUntil[mid] = now.Add(bannerTMDBMissCooldown)
}

func clearBannerTMDBStateForTest() {
	bannerTMDBMu.Lock()
	defer bannerTMDBMu.Unlock()
	bannerTMDBQueue = nil
	bannerTMDBMissUntil = make(map[int64]time.Time)
}

func waitBannerTMDBIdleForTest(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		bannerTMDBMu.Lock()
		idle := !bannerTMDBRunning && len(bannerTMDBQueue) == 0
		bannerTMDBMu.Unlock()
		if idle {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}
