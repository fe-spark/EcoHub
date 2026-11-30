package banner

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"server/internal/infra/syslog"
	"server/internal/model"
)

var (
	bannerAutoSyncMu         sync.Mutex
	bannerAutoSyncRunning    bool
	bannerAutoSyncPending    bool
	bannerAutoSyncIncludeAll bool

	sourceSyncMu      sync.Mutex
	sourceSyncRunning = make(map[string]bool)
	sourceSyncPending = make(map[string]bool)
	sourceSyncReset   = make(map[string]bool)
	sourceExecLocks   sync.Map // map[string]*sync.Mutex
)

func lockSourceBannerExec(sourceID string) func() {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return func() {}
	}
	v, _ := sourceExecLocks.LoadOrStore(sourceID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func scheduleSourceBannerSync(sourceID string, reset bool) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return
	}
	sourceSyncMu.Lock()
	if reset {
		sourceSyncReset[sourceID] = true
	}
	if sourceSyncRunning[sourceID] {
		sourceSyncPending[sourceID] = true
		sourceSyncMu.Unlock()
		return
	}
	sourceSyncRunning[sourceID] = true
	sourceSyncMu.Unlock()

	go runSourceBannerSyncWorker(sourceID)
}

func hasPendingSourceBannerSync(sourceID string) bool {
	sourceSyncMu.Lock()
	pending := sourceSyncPending[sourceID]
	sourceSyncMu.Unlock()
	return pending
}

func runSourceBannerSyncWorker(sourceID string) {
	defer func() {
		if r := recover(); r != nil {
			syslog.Errorf("[Banner] 异步按配置重排发生异常 source=%s: %v", sourceID, r)
			publishBannerProgress(BannerTaskProgress{
				SourceId: sourceID,
				Phase:    "error",
				Message:  "重排任务异常中止",
			})
		}
		sourceSyncMu.Lock()
		delete(sourceSyncRunning, sourceID)
		delete(sourceSyncPending, sourceID)
		delete(sourceSyncReset, sourceID)
		sourceSyncMu.Unlock()
	}()

	for {
		sourceSyncMu.Lock()
		reset := sourceSyncReset[sourceID]
		delete(sourceSyncReset, sourceID)
		sourceSyncMu.Unlock()

		if _, err := BannerSvc.SyncSourceBannerWithReset(context.Background(), sourceID, reset); err != nil {
			syslog.Warnf("[Banner] 保存轮播设置后异步重排跳过 source=%s: %v", sourceID, err)
			if !hasPendingSourceBannerSync(sourceID) {
				if errors.Is(err, ErrBannerAutoSyncStale) {
					clearBannerProgress(sourceID)
				} else if GetBannerProgress(sourceID).Phase == "arranging" {
					cfg, cfgErr := GetBannerQuickConfig(context.Background(), sourceID)
					if cfgErr == nil && cfg != nil && cfg.ManualMode {
						clearBannerProgress(sourceID)
					} else {
						publishBannerProgress(BannerTaskProgress{
							SourceId: sourceID,
							Phase:    "error",
							Message:  err.Error(),
						})
					}
				}
			}
		}
		sourceSyncMu.Lock()
		if !sourceSyncPending[sourceID] {
			delete(sourceSyncRunning, sourceID)
			sourceSyncMu.Unlock()
			return
		}
		delete(sourceSyncPending, sourceID)
		sourceSyncMu.Unlock()
	}
}

func waitSourceBannerSyncIdleForTest(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		sourceSyncMu.Lock()
		idle := len(sourceSyncRunning) == 0 && len(sourceSyncPending) == 0
		sourceSyncMu.Unlock()
		if idle {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (s *BannerService) runBatchBannerSync(includeAllNonManual bool) {
	bannerAutoSyncMu.Lock()
	if includeAllNonManual {
		bannerAutoSyncIncludeAll = true
	}
	if bannerAutoSyncRunning {
		bannerAutoSyncPending = true
		bannerAutoSyncMu.Unlock()
		return
	}
	bannerAutoSyncRunning = true
	runAll := bannerAutoSyncIncludeAll
	bannerAutoSyncIncludeAll = false
	bannerAutoSyncMu.Unlock()
	defer func() {
		bannerAutoSyncMu.Lock()
		bannerAutoSyncRunning = false
		bannerAutoSyncPending = false
		bannerAutoSyncIncludeAll = false
		bannerAutoSyncMu.Unlock()
	}()

	for {
		listCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		var configs []model.BannerQuickConfig
		var err error
		if runAll {
			configs, err = ListNonManualBannerConfigs(listCtx)
		} else {
			configs, err = ListAutoSyncBannerConfigs(listCtx)
		}
		cancel()
		if err != nil {
			syslog.Errorf("[Banner] 查询自动排片配置失败: %v", err)
		} else if len(configs) > 0 {
			syslog.Infof("[Banner] 开始执行批量重排 sites=%d includeAll=%t", len(configs), runAll)
			for _, cfg := range configs {
				s.syncBatchConfigItem(cfg, runAll)
			}
		}

		bannerAutoSyncMu.Lock()
		if !bannerAutoSyncPending {
			bannerAutoSyncRunning = false
			bannerAutoSyncIncludeAll = false
			bannerAutoSyncMu.Unlock()
			return
		}
		runAll = bannerAutoSyncIncludeAll
		bannerAutoSyncPending = false
		bannerAutoSyncIncludeAll = false
		bannerAutoSyncMu.Unlock()
	}
}

func (s *BannerService) syncBatchConfigItem(cfg model.BannerQuickConfig, runAll bool) {
	sourceID := strings.TrimSpace(cfg.SourceId)
	if sourceID == "" {
		return
	}
	unlock := lockSourceBannerExec(sourceID)
	defer unlock()
	defer func() {
		if r := recover(); r != nil {
			syslog.Errorf("[Banner] 批量重排站点发生异常 source=%s: %v", sourceID, r)
			publishBannerProgress(BannerTaskProgress{
				SourceId: sourceID,
				Phase:    "error",
				Message:  "重排任务异常中止",
			})
		}
	}()

	// 持锁后重读并校验最新配置，避免等待期间已被切换为手动模式或修改配额。
	resolvedID, freshCfg, err := s.validateSyncSourceConfig(context.Background(), sourceID)
	if err != nil {
		clearBannerProgress(sourceID)
		syslog.Warnf("[Banner] 跳过批量重排 source=%s: %v", sourceID, err)
		return
	}
	if !runAll && !freshCfg.AutoSync {
		return
	}
	strategy := strings.TrimSpace(freshCfg.Strategy)
	_, _, syncErr := syncConfiguredBannerSlots(
		context.Background(),
		resolvedID,
		strategy,
		freshCfg.Quotas,
		freshCfg.AutoScrape,
		freshCfg.FilterUnscraped,
		freshCfg.ConfigVersion,
		!runAll,
		false,
	)
	if syncErr != nil {
		if errors.Is(syncErr, ErrBannerAutoSyncStale) {
			syslog.Infof("[Banner] 批量重排期间配置已变更或关闭，跳过覆盖 source=%s strategy=%s", resolvedID, strategy)
			return
		}
		syslog.Warnf("[Banner] 批量重排跳过 source=%s strategy=%s: %v", resolvedID, strategy, syncErr)
	}
}
