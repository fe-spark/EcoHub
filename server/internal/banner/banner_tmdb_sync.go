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
	cfg, err := tmdb.TMDBSvc.GetConfig()
	if err != nil || !cfg.Enabled || !cfg.Configured {
		return
	}
	mids := extractUnscrapedBannerMIDs(slots)
	if len(mids) == 0 {
		return
	}

	bannerTMDBMu.Lock()
	enqueueBannerTMDBJobLocked(sourceID, mids)
	if bannerTMDBRunning {
		bannerTMDBMu.Unlock()
		return
	}
	bannerTMDBRunning = true
	bannerTMDBMu.Unlock()

	go runBannerTMDBWorker()
}

// triggerBannerTMDBEnrichIfEnabled 读取站点已保存配置，开启自动刮削开关时触发异步 TMDB 补全。
func triggerBannerTMDBEnrichIfEnabled(ctx context.Context, sourceID string, slots []model.BannerSlot) {
	if len(slots) == 0 {
		return
	}
	cfg, err := GetBannerQuickConfig(ctx, sourceID)
	if err != nil || cfg == nil || !cfg.AutoScrape {
		return
	}
	scheduleBannerTMDBEnrich(sourceID, slots)
}

// enrichSlotsSync 在站点开启 autoScrape 且全局 TMDB 启用时，对尚未刮削的轮播槽位即时执行一次按需补全，
// 用于一键排片预览与单条手动添加/换片，使返回给前端的结果立刻包含 TMDB 高清图与标识。
func enrichSlotsSync(ctx context.Context, sourceID string, slots []model.BannerSlot, persistSlot bool) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" || len(slots) == 0 || sourcecatalog.IsSourceDeleting(sourceID) {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	qCfg, err := GetBannerQuickConfig(ctx, sourceID)
	if err != nil || qCfg == nil || !qCfg.AutoScrape {
		return
	}
	tCfg, err := tmdb.TMDBSvc.GetConfig()
	if err != nil || !tCfg.Enabled || !tCfg.Configured {
		return
	}

	mids := extractUnscrapedBannerMIDs(slots)
	if len(mids) == 0 {
		return
	}

	scrapedMap := tmdb.LoadScrapedTMDBMids(ctx, mids)
	now := time.Now()
	pending := make([]int64, 0, len(mids))
	for _, mid := range mids {
		if tid := scrapedMap[mid]; tid > 0 {
			continue
		}
		if !isBannerTMDBInCooldown(mid, now) {
			pending = append(pending, mid)
		}
	}

	var mu sync.Mutex
	var stats bannerTMDBStats
	stats.Total = len(mids)
	stats.Linked = len(scrapedMap)

	if len(pending) > 0 {
		syslog.Infof("[Banner][TMDB] 开始即时补全轮播 TMDB 刮削 source=%s pending=%d persist=%t", sourceID, len(pending), persistSlot)
		workerCount := 3
		if len(pending) < workerCount {
			workerCount = len(pending)
		}
		jobs := make(chan int64, len(pending))
		for _, mid := range pending {
			jobs <- mid
		}
		close(jobs)

		var wg sync.WaitGroup
		for w := 0; w < workerCount; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() {
					if r := recover(); r != nil {
						syslog.Errorf("[Banner][TMDB] 即时刮削工作协程发生异常: %v", r)
					}
				}()
				for mid := range jobs {
					if ctx.Err() != nil {
						mu.Lock()
						stats.Skipped++
						mu.Unlock()
						continue
					}
					itemCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
					outcome, scrapeErr := tmdb.TMDBSvc.AutoScrapeFilmIfUnscraped(itemCtx, mid)
					cancel()
					if scrapeErr != nil {
						mu.Lock()
						stats.Failed++
						mu.Unlock()
						syslog.Warnf("[Banner][TMDB] 即时刮削失败 source=%s mid=%d: %v", sourceID, mid, scrapeErr)
						continue
					}
					mu.Lock()
					switch {
					case outcome.Scraped && outcome.TmdbID > 0:
						scrapedMap[mid] = outcome.TmdbID
						stats.Scraped++
					case outcome.AlreadyScraped && outcome.TmdbID > 0:
						scrapedMap[mid] = outcome.TmdbID
						stats.Linked++
					case outcome.HasCustomImage:
						stats.Skipped++
					default:
						stats.Miss++
						markBannerTMDBCooldown(mid, time.Now())
					}
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
	}

	for i := range slots {
		if slots[i].TmdbID > 0 || slots[i].ImageMode == model.BannerImageCustom {
			continue
		}
		if tid := scrapedMap[slots[i].Mid]; tid > 0 {
			slots[i].TmdbID = tid
			if persistSlot {
				if _, updErr := UpdateBannerSlotTMDBID(ctx, sourceID, slots[i].Mid, tid); updErr != nil {
					syslog.Warnf("[Banner][TMDB] 回填轮播 TMDB 标识失败 source=%s mid=%d tmdbId=%d: %v", sourceID, slots[i].Mid, tid, updErr)
				}
			}
		}
	}

	if stats.Scraped > 0 || stats.Linked > 0 || stats.Miss > 0 || stats.Failed > 0 {
		syslog.Infof("[Banner][TMDB] 轮播即时刮削完成 source=%s total=%d scraped=%d linked=%d skipped=%d miss=%d failed=%d",
			sourceID, stats.Total, stats.Scraped, stats.Linked, stats.Skipped, stats.Miss, stats.Failed)
	}
}

// filterScrapedSlots 过滤掉尚未刮削成功的轮播槽位，仅保留已有有效 TMDB 关联的影片并重排 Sort。
func filterScrapedSlots(ctx context.Context, slots []model.BannerSlot) []model.BannerSlot {
	if len(slots) == 0 {
		return slots
	}
	missingMids := make([]int64, 0)
	seen := make(map[int64]struct{})
	for _, slot := range slots {
		if slot.TmdbID == 0 && slot.Mid > 0 {
			if _, ok := seen[slot.Mid]; !ok {
				seen[slot.Mid] = struct{}{}
				missingMids = append(missingMids, slot.Mid)
			}
		}
	}
	scrapedMap := tmdb.LoadScrapedTMDBMids(ctx, missingMids)
	out := make([]model.BannerSlot, 0, len(slots))
	for _, slot := range slots {
		if slot.TmdbID == 0 {
			if tid := scrapedMap[slot.Mid]; tid > 0 {
				slot.TmdbID = tid
			}
		}
		if slot.TmdbID <= 0 {
			continue
		}
		slot.Sort = int64(len(out) + 1)
		out = append(out, slot)
	}
	return out
}

func extractUnscrapedBannerMIDs(slots []model.BannerSlot) []int64 {
	mids := make([]int64, 0, len(slots))
	seen := make(map[int64]struct{}, len(slots))
	for _, slot := range slots {
		if slot.Mid <= 0 || slot.TmdbID > 0 || slot.ImageMode == model.BannerImageCustom {
			continue
		}
		if _, ok := seen[slot.Mid]; ok {
			continue
		}
		seen[slot.Mid] = struct{}{}
		mids = append(mids, slot.Mid)
	}
	return mids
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
	if sourceID == "" || len(mids) == 0 || sourcecatalog.IsSourceDeleting(sourceID) {
		return stats
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cfg, err := tmdb.TMDBSvc.GetConfig()
	if err != nil {
		syslog.Warnf("[Banner][TMDB] 读取 TMDB 配置失败，跳过轮播刮削 source=%s: %v", sourceID, err)
		return stats
	}
	if !cfg.Enabled || !cfg.Configured {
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
	}

	for i, mid := range pending {
		if ctx.Err() != nil {
			stats.Skipped += len(pending) - i
			break
		}
		itemCtx, cancel := context.WithTimeout(ctx, bannerTMDBItemTimeout)
		outcome, scrapeErr := tmdb.TMDBSvc.AutoScrapeFilmIfUnscraped(itemCtx, mid)
		cancel()
		if scrapeErr != nil {
			stats.Failed++
			syslog.Warnf("[Banner][TMDB] 轮播自动刮削失败 source=%s mid=%d: %v", sourceID, mid, scrapeErr)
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
	}

	if stats.Scraped > 0 || stats.Linked > 0 || stats.Miss > 0 || stats.Failed > 0 {
		syslog.Infof("[Banner][TMDB] 轮播自动刮削补全完成 source=%s total=%d scraped=%d linked=%d skipped=%d miss=%d failed=%d",
			sourceID, stats.Total, stats.Scraped, stats.Linked, stats.Skipped, stats.Miss, stats.Failed)
	}
	return stats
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
