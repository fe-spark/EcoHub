package banner

import (
	"context"
	"errors"
	"strings"
	"time"

	"server/internal/film/catalog"
	"server/internal/infra/syslog"
	"server/internal/sourcecatalog"
)

// BannerSyncResult 手动触发按配置重新排片的返回结果。
type BannerSyncResult struct {
	View         BannerListView  `json:"view"`
	MatchedCount int             `json:"matchedCount"`
	Skipped      []BannerSkipped `json:"skipped"`
}

// EnsureDefaultPrimaryBannerConfig 在当前主站尚无排片配置且轮播为空时，按其可见一级分类初始化默认豆瓣推荐配置。
func (s *BannerService) EnsureDefaultPrimaryBannerConfig(ctx context.Context) error {
	primary := sourcecatalog.CurrentPrimarySource()
	if primary == nil {
		return nil
	}
	sourceID := strings.TrimSpace(primary.Id)
	if sourceID == "" || sourcecatalog.IsSourceDeleting(sourceID) {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	// 快速路径：已有排片配置时无需再查分类树。
	if existing, err := GetBannerQuickConfig(ctx, sourceID); err != nil {
		return err
	} else if existing != nil {
		return nil
	}
	cats := catalog.SourceRootTypeIDs(sourceID)
	if len(cats) == 0 {
		return nil
	}
	created, err := EnsureDefaultBannerQuickConfig(ctx, sourceID, cats)
	if err != nil {
		syslog.Errorf("[Banner] 初始化主站默认轮播排片配置失败 source=%s: %v", sourceID, err)
		return err
	}
	if created {
		syslog.Infof("[Banner] 已按主站分类初始化默认轮播排片配置 source=%s strategy=douban quotas=%d autoSync=true autoScrape=true", sourceID, len(cats))
	}
	return nil
}

func (s *BannerService) validateSyncSourceConfig(ctx context.Context, sourceID string) (string, *BannerQuickConfigView, error) {
	src, _, _, err := resolveBannerSource(sourceID, true)
	if err != nil {
		return "", nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cfg, err := GetBannerQuickConfig(ctx, src.Id)
	if err != nil {
		return "", nil, err
	}
	if cfg != nil && cfg.ManualMode {
		return "", nil, bannerInputErr("当前为手动排片模式，请先关闭手动排片")
	}
	if cfg == nil || len(cfg.Quotas) == 0 {
		return "", nil, bannerInputErr("当前采集站尚未保存一键排片配置")
	}
	if _, ok := bannerStrategies[strings.TrimSpace(cfg.Strategy)]; !ok {
		return "", nil, bannerInputErr("当前采集站排片策略配置无效")
	}
	return src.Id, cfg, nil
}

// SyncSourceBanner 立即按指定采集站保存的一键排片配置增量重排（保留同片自定义覆盖项与已刮削标识）。
func (s *BannerService) SyncSourceBanner(ctx context.Context, sourceID string) (BannerSyncResult, error) {
	return s.SyncSourceBannerWithReset(ctx, sourceID, false)
}

// SyncSourceBannerWithReset 立即按指定采集站保存的一键排片配置重新排片；reset 为 true 时清空旧槽位状态后全量重排。
func (s *BannerService) SyncSourceBannerWithReset(ctx context.Context, sourceID string, reset bool) (BannerSyncResult, error) {
	src, _, _, err := resolveBannerSource(sourceID, true)
	if err != nil {
		return BannerSyncResult{}, err
	}
	unlock := lockSourceBannerExec(src.Id)
	defer unlock()

	resolvedID, cfg, err := s.validateSyncSourceConfig(ctx, src.Id)
	if err != nil {
		return BannerSyncResult{}, err
	}

	matchedCount, skipped, err := syncConfiguredBannerSlots(ctx, resolvedID, cfg.Strategy, cfg.Quotas, cfg.AutoScrape, cfg.FilterUnscraped, cfg.ConfigVersion, false, reset)
	if err != nil {
		if errors.Is(err, ErrBannerAutoSyncStale) {
			syslog.Warnf("[Banner] 手动重排期间配置已变更，放弃本次覆盖 source=%s", resolvedID)
			return BannerSyncResult{}, bannerInputErr("排片配置在重排期间已被修改，请重试")
		}
		return BannerSyncResult{}, err
	}
	view, err := s.List(resolvedID)
	if err != nil {
		return BannerSyncResult{}, err
	}
	return BannerSyncResult{
		View:         view,
		MatchedCount: matchedCount,
		Skipped:      skipped,
	}, nil
}

// SyncSourceBannerAsync 校验已保存配置后立即在后台按配置增量重排并推送 SSE 进度。
func (s *BannerService) SyncSourceBannerAsync(ctx context.Context, sourceID string) error {
	return s.SyncSourceBannerAsyncWithReset(ctx, sourceID, false)
}

// SyncSourceBannerAsyncWithReset 校验已保存配置后立即在后台按配置重排；reset 为 true 时不继承旧槽位覆盖与刮削标识。
func (s *BannerService) SyncSourceBannerAsyncWithReset(ctx context.Context, sourceID string, reset bool) error {
	resolvedID, _, err := s.validateSyncSourceConfig(ctx, sourceID)
	if err != nil {
		return err
	}
	publishBannerProgress(BannerTaskProgress{
		SourceId: resolvedID,
		Phase:    "arranging",
	})
	scheduleSourceBannerSync(resolvedID, reset)
	return nil
}

type quickSettingsSyncMode int

const (
	quickSettingsSyncSkip quickSettingsSyncMode = iota
	quickSettingsSyncBlocking
	quickSettingsSyncAsync
)

// SaveQuickSettings 保存指定采集站的轮播设置并同步重排（供服务端测试与同步流程调用）。
func (s *BannerService) SaveQuickSettings(ctx context.Context, sourceID string, in BannerQuickSettingsInput) (*BannerQuickConfigView, error) {
	return s.saveQuickSettings(ctx, sourceID, in, quickSettingsSyncBlocking)
}

// SaveQuickSettingsAsync 保存指定采集站的轮播设置后立即返回，重排与刮削通过后台队列与 SSE 推进。
func (s *BannerService) SaveQuickSettingsAsync(ctx context.Context, sourceID string, in BannerQuickSettingsInput) (*BannerQuickConfigView, error) {
	return s.saveQuickSettings(ctx, sourceID, in, quickSettingsSyncAsync)
}

// SaveQuickSettingsOnly 仅保存指定采集站的轮播设置，不立即重排，供前端先保存后询问是否清空重排。
func (s *BannerService) SaveQuickSettingsOnly(ctx context.Context, sourceID string, in BannerQuickSettingsInput) (*BannerQuickConfigView, error) {
	return s.saveQuickSettings(ctx, sourceID, in, quickSettingsSyncSkip)
}

func (s *BannerService) saveQuickSettings(ctx context.Context, sourceID string, in BannerQuickSettingsInput, mode quickSettingsSyncMode) (*BannerQuickConfigView, error) {
	src, _, _, err := resolveBannerSource(sourceID, true)
	if err != nil {
		return nil, err
	}
	cfg, err := SaveBannerQuickSettings(ctx, src.Id, in)
	if err != nil {
		return nil, err
	}
	syslog.Infof("[Banner] 保存轮播设置 source=%s manualMode=%t strategy=%s quotas=%d autoSync=%t autoScrape=%t filterUnscraped=%t mode=%d",
		src.Id, cfg.ManualMode, cfg.Strategy, len(cfg.Quotas), cfg.AutoSync, cfg.AutoScrape, cfg.FilterUnscraped, mode)
	if cfg.ManualMode {
		cancelBannerTMDBEnrich(src.Id)
		clearBannerProgress(src.Id)
		return cfg, nil
	}
	if !cfg.AutoScrape {
		cancelBannerTMDBEnrich(src.Id)
	}
	if mode == quickSettingsSyncSkip {
		return cfg, nil
	}
	if strings.TrimSpace(cfg.Strategy) != "" && len(cfg.Quotas) > 0 {
		if mode == quickSettingsSyncAsync {
			publishBannerProgress(BannerTaskProgress{
				SourceId: src.Id,
				Phase:    "arranging",
			})
			scheduleSourceBannerSync(src.Id, false)
		} else if _, syncErr := s.SyncSourceBanner(ctx, src.Id); syncErr != nil {
			syslog.Warnf("[Banner] 保存轮播设置后立即重排跳过 source=%s: %v", src.Id, syncErr)
			cfg.SyncWarning = syncErr.Error()
		} else {
			cfg.Rearranged = true
		}
	} else if in.AutoScrape != nil && *in.AutoScrape && isGlobalTMDBReady() {
		if slots, listErr := ListBannerSlotsCtx(ctx, src.Id); listErr == nil && len(slots) > 0 {
			scheduleBannerTMDBEnrich(src.Id, slots)
		}
	}
	return cfg, nil
}

func syncConfiguredBannerSlots(
	ctx context.Context,
	sourceID, strategy string,
	quotas []BannerQuota,
	autoScrape, filterUnscrapedCfg bool,
	configVersion int64,
	requireAutoSync, resetSlots bool,
) (int, []BannerSkipped, error) {
	publishBannerProgress(BannerTaskProgress{
		SourceId: sourceID,
		Phase:    "arranging",
	})
	failProgress := func(err error) {
		if errors.Is(err, ErrBannerAutoSyncStale) {
			clearBannerProgress(sourceID)
			return
		}
		publishBannerProgress(BannerTaskProgress{
			SourceId: sourceID,
			Phase:    "error",
			Message:  err.Error(),
		})
	}
	syncCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	slots, skipped, err := generateQuickSlots(syncCtx, sourceID, strategy, quotas)
	if err != nil {
		failProgress(err)
		return 0, nil, err
	}
	if len(slots) == 0 {
		err := bannerInputErr("未匹配到可播影片，已保留当前轮播")
		failProgress(err)
		return 0, nil, err
	}
	tmdbReady := isGlobalTMDBReady()
	filterUnscraped := autoScrape && filterUnscrapedCfg && tmdbReady
	if filterUnscraped {
		enrichSlotsSync(syncCtx, sourceID, slots, false, true)
		slots = filterScrapedSlots(syncCtx, slots)
		if len(slots) == 0 {
			err := bannerInputErr("未匹配到已刮削成功的影片，已保留当前轮播")
			failProgress(err)
			return 0, nil, err
		}
	}

	dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dbCancel()
	guard := &BannerAutoSyncGuard{
		ExpectedStrategy: strategy,
		ExpectedVersion:  configVersion,
		RequireAutoSync:  requireAutoSync,
		ResetSlots:       resetSlots,
	}
	changed, err := ReplaceBannerSlotsAuto(dbCtx, sourceID, slots, time.Now(), guard)
	if err != nil {
		failProgress(err)
		return 0, nil, err
	}
	syslog.Infof("[Banner] 按配置重排完成 source=%s strategy=%s matched=%d updated=%t autoScrape=%t filterUnscraped=%t",
		sourceID, strategy, len(slots), changed, autoScrape, filterUnscraped)
	if autoScrape && !filterUnscraped && tmdbReady && len(extractUnscrapedBannerMIDs(slots)) > 0 {
		scheduleBannerTMDBEnrich(sourceID, slots)
	} else {
		publishBannerProgress(BannerTaskProgress{
			SourceId: sourceID,
			Phase:    "done",
		})
	}
	return len(slots), skipped, nil
}

// SyncAllAutoBanners 在采集及检索封口完成后，按各站点已保存的排片策略与配额自动重新排片（串行防重入，连续触发自动合并）。
func (s *BannerService) SyncAllAutoBanners() {
	s.runBatchBannerSync(false)
}

// SyncAllNonManualBanners 在全局 TMDB 刮削配置变更后，对所有非手动排片且已配置策略的站点重新排片一次。
func (s *BannerService) SyncAllNonManualBanners() {
	s.runBatchBannerSync(true)
}
