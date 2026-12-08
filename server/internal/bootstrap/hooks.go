package bootstrap

import (
	"context"
	"sync"
	"time"

	"server/internal/analytics"
	"server/internal/banner"
	"server/internal/collect"
	"server/internal/collectctl"
	"server/internal/film"
	filmcache "server/internal/film/cache"
	"server/internal/film/catalog"
	filmsnapshot "server/internal/film/snapshot"
	"server/internal/film/writer"
	"server/internal/infra/db"
	"server/internal/infra/syslog"
	"server/internal/model"
	"server/internal/notify"
	"server/internal/portal"
	"server/internal/recommend"
	"server/internal/siteops"
	"server/internal/tmdb"

	"gorm.io/gorm"
)

const homeAutoSyncDebounce = 150 * time.Millisecond

var (
	wireOnce        sync.Once
	homeSyncMu      sync.Mutex
	homeSyncTimerMu sync.Mutex
	homeSyncTimer   *time.Timer
)

func runHomeAutoSync() {
	homeSyncMu.Lock()
	defer homeSyncMu.Unlock()
	if db.Mdb == nil || collect.IsCollecting() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := banner.BannerSvc.EnsureDefaultPrimaryBannerConfig(ctx); err != nil {
		syslog.Warnf("[Banner] 初始化主站默认轮播排片配置失败: %v", err)
	}
	cancel()
	recommend.HomeRecommendSvc.SyncAllAutoGroups()
	banner.BannerSvc.SyncAllAutoBanners()
}

func scheduleHomeAutoSync() {
	homeSyncTimerMu.Lock()
	if homeSyncTimer != nil {
		homeSyncTimer.Stop()
	}
	homeSyncTimer = time.AfterFunc(homeAutoSyncDebounce, runHomeAutoSync)
	homeSyncTimerMu.Unlock()
}

// RunHomeAutoSync 取消防抖并立即执行一次默认轮播初始化与首页自动重排（供首次启动检索就绪后调用）。
func RunHomeAutoSync() {
	homeSyncTimerMu.Lock()
	if homeSyncTimer != nil {
		homeSyncTimer.Stop()
		homeSyncTimer = nil
	}
	homeSyncTimerMu.Unlock()
	runHomeAutoSync()
}

// Wire 装配跨业务域的运行时回调钩子，幂等执行。
func Wire() {
	wireOnce.Do(func() {
		collect.RegisterNotifyDispatcher(collect.NotifyDispatcher{
			OnBatchSummary: func(payload model.CollectBatchNotifyPayload) {
				notify.NotifySvc.PublishBatchSummary(payload)
			},
			OnSourceFailed: func(sourceID, sourceName, reason string) {
				notify.NotifySvc.PublishSourceFailed(sourceID, sourceName, reason)
			},
			OnCronFailed: func(taskID, remark, reason string) {
				notify.NotifySvc.PublishCronFailed(taskID, remark, reason)
			},
		})
		film.OnRefreshFilms = collect.SpiderSvc.CollectFilms
		film.OnRefreshOriginSourceFilm = collect.RefreshOriginSourceFilm
		catalog.OnOriginIndexReady = func(ctx context.Context, gdb *gorm.DB, createdNow bool) {
			syncedMids, _, err := writer.ReplayPendingCrossImportedFilms(ctx, gdb, createdNow)
			if err != nil {
				syslog.Warnf("[CrossSource] 索引就绪后补追来源失败: %v", err)
				return
			}
			if len(syncedMids) > 0 {
				_, _, _ = filmsnapshot.UpsertActiveSnapshotsByMids(syncedMids...)
				filmsnapshot.FlushSnapshotCacheInvalidation()
				filmcache.ClearAllSearchTagsCache()
				filmcache.ClearProvideListCache()
			}
		}
		film.IsFilmCollectingFn = collect.IsCollecting
		film.SetInventoryStatsCollectingChecker(collect.IsCollecting)
		collect.RegisterCollectDoneHook(func() {
			film.RefreshInventoryStatsAsync()
			// 等采集批次与检索索引封口全部结束后再初始化默认排片并同步自动榜单/轮播。
			if !collect.IsCollecting() {
				scheduleHomeAutoSync()
			}
		})
		filmsnapshot.AddSearchIndexProgressListener(func(p filmsnapshot.SearchIndexProgress) {
			if p.Status != "done" {
				return
			}
			// 仅触发异步防抖定时器，不在 searchRebuild.mu 持锁广播栈内同步调用 collect.IsCollecting() 获取 collectLifecycle.mu。
			scheduleHomeAutoSync()
		})
		collectctl.OnPrimarySwitched = func(targetSourceID string) error {
			_, err := portal.IndexSvc.IndexPage(targetSourceID)
			return err
		}
		tmdb.RegisterConfigUpdatedHook(func() {
			go banner.BannerSvc.SyncAllNonManualBanners()
		})
		siteops.OnResetRecoverAccess = func() {
			analytics.Start()
			_ = InitSvc.AnalyticsConfigInit()
		}
		siteops.OnResetRecoverCrontab = func() { _ = InitSvc.CollectCrontabInit() }
		siteops.OnResetReinitSite = InitSvc.ReinitAfterReset
	})
}

func init() {
	Wire()
}
