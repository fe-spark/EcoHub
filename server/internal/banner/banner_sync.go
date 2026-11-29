package banner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"server/internal/film/catalog"
	"server/internal/infra/syslog"
	"server/internal/sourcecatalog"
)

var (
	bannerAutoSyncMu      sync.Mutex
	bannerAutoSyncRunning bool
	bannerAutoSyncPending bool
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

// SyncSourceBanner 立即按指定采集站保存的一键排片配置重新排片。
func (s *BannerService) SyncSourceBanner(ctx context.Context, sourceID string) (BannerSyncResult, error) {
	src, _, _, err := resolveBannerSource(sourceID, true)
	if err != nil {
		return BannerSyncResult{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cfg, err := GetBannerQuickConfig(ctx, src.Id)
	if err != nil {
		return BannerSyncResult{}, err
	}
	if cfg == nil || len(cfg.Quotas) == 0 {
		return BannerSyncResult{}, bannerInputErr("当前采集站尚未保存一键排片配置")
	}
	if _, ok := bannerStrategies[strings.TrimSpace(cfg.Strategy)]; !ok {
		return BannerSyncResult{}, bannerInputErr("当前采集站排片策略配置无效")
	}

	syncCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	slots, skipped, err := generateQuickSlots(syncCtx, src.Id, cfg.Strategy, cfg.Quotas)
	if err != nil {
		syslog.Errorf("[Banner] 手动按配置重排失败 source=%s strategy=%s: %v", src.Id, cfg.Strategy, err)
		return BannerSyncResult{}, err
	}
	if len(slots) == 0 {
		syslog.Warnf("[Banner] 手动按配置重排未命中可播影片，保留现有轮播 source=%s strategy=%s", src.Id, cfg.Strategy)
		return BannerSyncResult{}, bannerInputErr("未匹配到可播影片，已保留当前轮播")
	}
	if cfg.AutoScrape && cfg.FilterUnscraped {
		enrichSlotsSync(syncCtx, src.Id, slots, false)
		slots = filterScrapedSlots(syncCtx, slots)
		if len(slots) == 0 {
			syslog.Warnf("[Banner] 手动按配置重排过滤未刮削后无可用影片，保留现有轮播 source=%s strategy=%s", src.Id, cfg.Strategy)
			return BannerSyncResult{}, bannerInputErr("未匹配到已刮削成功的影片，已保留当前轮播")
		}
	}

	dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer dbCancel()
	guard := &BannerAutoSyncGuard{
		ExpectedStrategy: cfg.Strategy,
		ExpectedVersion:  cfg.ConfigVersion,
		RequireAutoSync:  false,
	}
	changed, err := ReplaceBannerSlotsAuto(dbCtx, src.Id, slots, time.Now(), guard)
	if err != nil {
		if errors.Is(err, ErrBannerAutoSyncStale) {
			syslog.Warnf("[Banner] 手动重排期间配置已变更，放弃本次覆盖 source=%s", src.Id)
			return BannerSyncResult{}, bannerInputErr("排片配置在重排期间已被修改，请重试")
		}
		syslog.Errorf("[Banner] 手动按配置重排落库失败 source=%s strategy=%s: %v", src.Id, cfg.Strategy, err)
		return BannerSyncResult{}, err
	}
	syslog.Infof("[Banner] 手动按配置重排完成 source=%s strategy=%s matched=%d updated=%t autoScrape=%t filterUnscraped=%t",
		src.Id, cfg.Strategy, len(slots), changed, cfg.AutoScrape, cfg.FilterUnscraped)
	if cfg.AutoScrape && !cfg.FilterUnscraped {
		scheduleBannerTMDBEnrich(src.Id, slots)
	}
	view, err := s.List(src.Id)
	if err != nil {
		return BannerSyncResult{}, err
	}
	return BannerSyncResult{
		View:         view,
		MatchedCount: len(slots),
		Skipped:      skipped,
	}, nil
}

// SyncAllAutoBanners 在采集及检索封口完成后，按各站点已保存的排片策略与配额自动重新排片（串行防重入，连续触发自动合并）。
func (s *BannerService) SyncAllAutoBanners() {
	bannerAutoSyncMu.Lock()
	if bannerAutoSyncRunning {
		bannerAutoSyncPending = true
		bannerAutoSyncMu.Unlock()
		return
	}
	bannerAutoSyncRunning = true
	bannerAutoSyncMu.Unlock()
	defer func() {
		bannerAutoSyncMu.Lock()
		bannerAutoSyncRunning = false
		bannerAutoSyncPending = false
		bannerAutoSyncMu.Unlock()
	}()

	for {
		listCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		configs, err := ListAutoSyncBannerConfigs(listCtx)
		cancel()
		if err != nil {
			syslog.Errorf("[Banner] 查询自动排片配置失败: %v", err)
		} else if len(configs) > 0 {
			syslog.Infof("[Banner] 开始执行采集后自动重排 sites=%d", len(configs))
			for _, cfg := range configs {
				sourceID := strings.TrimSpace(cfg.SourceId)
				strategy := strings.TrimSpace(cfg.Strategy)
				if sourceID == "" || sourcecatalog.IsSourceDeleting(sourceID) {
					syslog.Warnf("[Banner] 跳过采集后自动重排：采集站不可用或正在删除 source=%s", sourceID)
					continue
				}
				if _, ok := bannerStrategies[strategy]; !ok {
					syslog.Warnf("[Banner] 跳过采集后自动重排：排片策略无效 source=%s strategy=%s", sourceID, strategy)
					continue
				}
				if _, _, _, err := resolveBannerSource(sourceID, true); err != nil {
					syslog.Warnf("[Banner] 跳过采集后自动重排：解析采集站失败 source=%s: %v", sourceID, err)
					continue
				}
				var quotas []BannerQuota
				if err := json.Unmarshal([]byte(cfg.QuotasJSON), &quotas); err != nil || len(quotas) == 0 {
					syslog.Warnf("[Banner] 跳过采集后自动重排：分类配额配置无效 source=%s", sourceID)
					continue
				}
				syncCtx, syncCancel := context.WithTimeout(context.Background(), 25*time.Second)
				slots, _, err := generateQuickSlots(syncCtx, sourceID, strategy, quotas)
				if err != nil {
					syncCancel()
					syslog.Errorf("[Banner] 采集后自动重排失败 source=%s strategy=%s: %v", sourceID, strategy, err)
					continue
				}
				if len(slots) == 0 {
					syncCancel()
					syslog.Warnf("[Banner] 采集后自动重排未命中可播影片，保留现有轮播 source=%s strategy=%s", sourceID, strategy)
					continue
				}
				filterUnscraped := cfg.AutoScrape && cfg.FilterUnscraped
				if filterUnscraped {
					enrichSlotsSync(syncCtx, sourceID, slots, false)
					slots = filterScrapedSlots(syncCtx, slots)
					if len(slots) == 0 {
						syncCancel()
						syslog.Warnf("[Banner] 采集后自动重排过滤未刮削后无可用影片，保留现有轮播 source=%s strategy=%s", sourceID, strategy)
						continue
					}
				}
				syncCancel()
				dbCtx, dbCancel := context.WithTimeout(context.Background(), 5*time.Second)
				guard := &BannerAutoSyncGuard{
					ExpectedStrategy: strategy,
					ExpectedVersion:  cfg.ConfigVersion,
					RequireAutoSync:  true,
				}
				changed, err := ReplaceBannerSlotsAuto(dbCtx, sourceID, slots, time.Now(), guard)
				dbCancel()
				if err != nil {
					if errors.Is(err, ErrBannerAutoSyncStale) {
						syslog.Infof("[Banner] 自动重排期间配置已变更或关闭，跳过覆盖 source=%s strategy=%s", sourceID, strategy)
						continue
					}
					syslog.Errorf("[Banner] 采集后自动重排落库失败 source=%s strategy=%s: %v", sourceID, strategy, err)
					continue
				}
				syslog.Infof("[Banner] 采集后自动重排完成 source=%s strategy=%s matched=%d updated=%t autoScrape=%t filterUnscraped=%t",
					sourceID, strategy, len(slots), changed, cfg.AutoScrape, filterUnscraped)
				if cfg.AutoScrape && !filterUnscraped {
					scheduleBannerTMDBEnrich(sourceID, slots)
				}
			}
		}

		bannerAutoSyncMu.Lock()
		if !bannerAutoSyncPending {
			bannerAutoSyncRunning = false
			bannerAutoSyncMu.Unlock()
			return
		}
		bannerAutoSyncPending = false
		bannerAutoSyncMu.Unlock()
	}
}
