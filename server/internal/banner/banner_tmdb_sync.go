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

func isGlobalTMDBReady() bool {
	cfg, err := tmdb.TMDBSvc.GetConfig()
	return err == nil && cfg.Enabled && cfg.Configured
}

// enrichSlotsSync 在站点非手动排片、开启 autoScrape 且全局 TMDB 启用时，对尚未刮削的轮播槽位即时执行一次按需补全，
// 用于一键排片预览、同步重排过滤与换片，使结果立刻包含 TMDB 高清图与标识。
func enrichSlotsSync(ctx context.Context, sourceID string, slots []model.BannerSlot, persistSlot, reportProgress bool) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" || len(slots) == 0 || sourcecatalog.IsSourceDeleting(sourceID) {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	qCfg, err := GetBannerQuickConfig(ctx, sourceID)
	if err != nil || qCfg == nil || qCfg.ManualMode || !qCfg.AutoScrape {
		return
	}
	if !isGlobalTMDBReady() {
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
	if reportProgress && len(pending) > 0 {
		publishBannerScrapeProgress(sourceID, "scraping", stats)
	}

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
						snap := stats
						mu.Unlock()
						if reportProgress {
							publishBannerScrapeProgress(sourceID, "scraping", snap)
						}
						continue
					}
					itemCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
					outcome, scrapeErr := tmdb.TMDBSvc.AutoScrapeFilmIfUnscraped(itemCtx, mid)
					cancel()
					if scrapeErr != nil {
						mu.Lock()
						stats.Failed++
						snap := stats
						mu.Unlock()
						if reportProgress {
							publishBannerScrapeProgress(sourceID, "scraping", snap)
						}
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
					snap := stats
					mu.Unlock()
					if reportProgress {
						publishBannerScrapeProgress(sourceID, "scraping", snap)
					}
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

// filterScrapedSlots 过滤掉尚未刮削成功的轮播槽位，仅保留已有有效 TMDB 关联或自定义图的槽位并重排 Sort。
func filterScrapedSlots(_ context.Context, slots []model.BannerSlot) []model.BannerSlot {
	if len(slots) == 0 {
		return slots
	}
	out := make([]model.BannerSlot, 0, len(slots))
	for _, slot := range slots {
		if slot.TmdbID <= 0 && slot.ImageMode != model.BannerImageCustom {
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
