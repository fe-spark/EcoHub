package banner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"server/internal/model"
	"server/internal/repobase"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BannerQuickConfigView 返回给前端的轮播一键排片已保存配置。
type BannerQuickConfigView struct {
	Strategy        string        `json:"strategy"`
	Quotas          []BannerQuota `json:"quotas"`
	ManualMode      bool          `json:"manualMode"`
	AutoSync        bool          `json:"autoSync"`
	AutoScrape      bool          `json:"autoScrape"`
	FilterUnscraped bool          `json:"filterUnscraped"`
	ConfigVersion   int64         `json:"-"`
	LastSyncedAt    *time.Time    `json:"lastSyncedAt,omitempty"`
	Rearranged      bool          `json:"rearranged,omitempty"`
	SyncWarning     string        `json:"syncWarning,omitempty"`
}

// BannerQuickConfigInput 发布排片时附带提交的配置快照。
type BannerQuickConfigInput struct {
	Strategy string        `json:"strategy"`
	Quotas   []BannerQuota `json:"quotas"`
	AutoSync *bool         `json:"autoSync,omitempty"`
}

func normalizeQuickConfigInput(in *BannerQuickConfigInput) (*BannerQuickConfigView, error) {
	if in == nil {
		return nil, nil
	}
	rawStrategy := strings.TrimSpace(in.Strategy)
	if rawStrategy == "" && len(in.Quotas) == 0 {
		return nil, nil
	}
	if _, ok := bannerStrategies[rawStrategy]; !ok {
		return nil, bannerInputErr("排片策略只能是 latest、hot、score、random 或 douban")
	}
	quotas, err := normalizeQuickQuotas(in.Quotas)
	if err != nil {
		return nil, err
	}
	autoSync := true
	if in.AutoSync != nil {
		autoSync = *in.AutoSync
	}
	now := time.Now()
	return &BannerQuickConfigView{
		Strategy:     rawStrategy,
		Quotas:       quotas,
		AutoSync:     autoSync,
		LastSyncedAt: &now,
	}, nil
}

func decodeQuickConfigRow(row model.BannerQuickConfig) *BannerQuickConfigView {
	var quotas []BannerQuota
	if strings.TrimSpace(row.QuotasJSON) != "" {
		_ = json.Unmarshal([]byte(row.QuotasJSON), &quotas)
	}
	if quotas == nil {
		quotas = make([]BannerQuota, 0)
	}
	return &BannerQuickConfigView{
		Strategy:        strings.TrimSpace(row.Strategy),
		Quotas:          quotas,
		ManualMode:      row.ManualMode,
		AutoSync:        row.AutoSync,
		AutoScrape:      row.AutoScrape,
		FilterUnscraped: row.AutoScrape && row.FilterUnscraped,
		ConfigVersion:   row.ConfigVersion,
		LastSyncedAt:    row.LastSyncedAt,
	}
}

// GetBannerQuickConfig 读取指定采集站保存的轮播一键排片配置。
func GetBannerQuickConfig(ctx context.Context, sourceID string) (*BannerQuickConfigView, error) {
	gdb, err := bannerDB()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var row model.BannerQuickConfig
	err = gdb.WithContext(ctx).Where("source_id = ?", strings.TrimSpace(sourceID)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeQuickConfigRow(row), nil
}

// ListAutoSyncBannerConfigs 列出所有未开启手动排片且开启采集后自动重新排片的站点配置。
func ListAutoSyncBannerConfigs(ctx context.Context) ([]model.BannerQuickConfig, error) {
	gdb, err := bannerDB()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	list := make([]model.BannerQuickConfig, 0)
	err = gdb.WithContext(ctx).
		Where("manual_mode = ? AND auto_sync = ? AND strategy <> ?", false, true, "").
		Order("source_id ASC").
		Find(&list).Error
	return list, err
}

// ListNonManualBannerConfigs 列出所有未开启手动排片且已配置策略的站点配置。
func ListNonManualBannerConfigs(ctx context.Context) ([]model.BannerQuickConfig, error) {
	gdb, err := bannerDB()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	list := make([]model.BannerQuickConfig, 0)
	err = gdb.WithContext(ctx).
		Where("manual_mode = ? AND strategy <> ?", false, "").
		Order("source_id ASC").
		Find(&list).Error
	return list, err
}

// EnsureDefaultBannerQuickConfig 在目标站点既无排片配置又无现有轮播时，按给定分类列表初始化默认豆瓣推荐配置（每类 1 部，开启自动重排）。
func EnsureDefaultBannerQuickConfig(ctx context.Context, sourceID string, categoryIDs []int64) (bool, error) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" || len(categoryIDs) == 0 {
		return false, nil
	}
	quotas := make([]BannerQuota, 0, len(categoryIDs))
	seen := make(map[int64]bool, len(categoryIDs))
	for _, id := range categoryIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		quotas = append(quotas, BannerQuota{CategoryID: id, Count: 1})
	}
	if len(quotas) == 0 {
		return false, nil
	}

	tmdbReady := isGlobalTMDBReady()
	bannerWriteMu.Lock()
	defer bannerWriteMu.Unlock()
	gdb, err := bannerDB()
	if err != nil {
		return false, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	quotasBytes, err := json.Marshal(quotas)
	if err != nil {
		return false, err
	}

	created := false
	err = gdb.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockBannerSource(tx, sourceID); err != nil {
			if errors.Is(err, ErrBannerSourceNotFound) {
				return nil
			}
			return err
		}
		var cfgCount int64
		if err := tx.Model(&model.BannerQuickConfig{}).Where("source_id = ?", sourceID).Count(&cfgCount).Error; err != nil {
			return err
		}
		if cfgCount > 0 {
			return nil
		}
		var slotCount int64
		if err := tx.Model(&model.BannerSlot{}).Where("source_id = ?", sourceID).Count(&slotCount).Error; err != nil {
			return err
		}
		if slotCount > 0 {
			return nil
		}
		row := model.BannerQuickConfig{
			SourceId:      sourceID,
			Strategy:      "douban",
			QuotasJSON:    string(quotasBytes),
			ManualMode:    false,
			AutoSync:      true,
			AutoScrape:    tmdbReady,
			ConfigVersion: 1,
			UpdatedAt:     time.Now(),
		}
		if err := tx.Create(&row).Error; err != nil {
			if isDuplicateKeyErr(err) {
				return nil
			}
			return err
		}
		created = true
		return nil
	})
	return created, err
}

func saveBannerQuickConfigTx(tx *gorm.DB, sourceID string, cfg *BannerQuickConfigView) error {
	if cfg == nil {
		return nil
	}
	quotasBytes, err := json.Marshal(cfg.Quotas)
	if err != nil {
		return err
	}
	sourceID = strings.TrimSpace(sourceID)
	var existing model.BannerQuickConfig
	nextVer := int64(1)
	if err := tx.Select("config_version").Where("source_id = ?", sourceID).First(&existing).Error; err == nil {
		nextVer = existing.ConfigVersion + 1
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	now := time.Now()
	row := model.BannerQuickConfig{
		SourceId:        sourceID,
		Strategy:        cfg.Strategy,
		QuotasJSON:      string(quotasBytes),
		AutoSync:        cfg.AutoSync,
		AutoScrape:      cfg.AutoScrape,
		FilterUnscraped: cfg.AutoScrape && cfg.FilterUnscraped,
		ConfigVersion:   nextVer,
		LastSyncedAt:    cfg.LastSyncedAt,
		UpdatedAt:       now,
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "source_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"strategy", "quotas_json", "auto_sync", "config_version", "last_synced_at", "updated_at"}),
	}).Create(&row).Error
}

// BannerQuickSettingsInput 保存轮播设置的请求参数（支持完整保存配置或局部切换开关）。
type BannerQuickSettingsInput struct {
	Strategy        *string       `json:"strategy,omitempty"`
	Quotas          []BannerQuota `json:"quotas,omitempty"`
	ManualMode      *bool         `json:"manualMode,omitempty"`
	AutoSync        *bool         `json:"autoSync,omitempty"`
	AutoScrape      *bool         `json:"autoScrape,omitempty"`
	FilterUnscraped *bool         `json:"filterUnscraped,omitempty"`
}

// SaveBannerQuickSettings 保存采集站的轮播设置（排片模式、排序策略、分类配额、自动重排、自动刮削与未刮削过滤）。
func SaveBannerQuickSettings(ctx context.Context, sourceID string, in BannerQuickSettingsInput) (*BannerQuickConfigView, error) {
	hasStrategyOrQuotas := in.Strategy != nil || in.Quotas != nil
	if !hasStrategyOrQuotas && in.ManualMode == nil && in.AutoSync == nil && in.AutoScrape == nil && in.FilterUnscraped == nil {
		return nil, bannerInputErr("请至少指定一项需要保存的轮播设置")
	}
	var nextStrategy string
	var quotasJSON string
	if hasStrategyOrQuotas {
		if in.Strategy == nil {
			return nil, bannerInputErr("请选择排序策略")
		}
		nextStrategy = strings.TrimSpace(*in.Strategy)
		if _, ok := bannerStrategies[nextStrategy]; !ok {
			return nil, bannerInputErr("排片策略只能是 latest、hot、score、random 或 douban")
		}
		quotas, err := normalizeQuickQuotas(in.Quotas)
		if err != nil {
			return nil, err
		}
		quotasBytes, err := json.Marshal(quotas)
		if err != nil {
			return nil, err
		}
		quotasJSON = string(quotasBytes)
	}

	tmdbReady := in.FilterUnscraped != nil && *in.FilterUnscraped && isGlobalTMDBReady()
	bannerWriteMu.Lock()
	defer bannerWriteMu.Unlock()
	gdb, err := bannerDB()
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	sourceID = strings.TrimSpace(sourceID)
	var saved model.BannerQuickConfig
	cacheInvalidated := false
	err = gdb.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockBannerSource(tx, sourceID); err != nil {
			return err
		}
		var row model.BannerQuickConfig
		err := tx.Where("source_id = ?", sourceID).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if !hasStrategyOrQuotas && in.AutoSync != nil {
				return bannerInputErr("当前采集站尚未设置排序策略与分类配额")
			}
			manualMode := in.ManualMode != nil && *in.ManualMode
			autoScrape := in.AutoScrape != nil && *in.AutoScrape
			if in.FilterUnscraped != nil && *in.FilterUnscraped {
				if !autoScrape {
					return bannerInputErr("请先开启排片后自动 TMDB 刮削")
				}
				if !tmdbReady {
					return bannerInputErr("请先在系统设置启用并配置 TMDB")
				}
			}
			now := time.Now()
			created := model.BannerQuickConfig{
				SourceId:        sourceID,
				Strategy:        nextStrategy,
				QuotasJSON:      quotasJSON,
				ManualMode:      manualMode,
				AutoSync:        in.AutoSync != nil && *in.AutoSync,
				AutoScrape:      autoScrape,
				FilterUnscraped: autoScrape && in.FilterUnscraped != nil && *in.FilterUnscraped,
				ConfigVersion:   1,
				UpdatedAt:       now,
			}
			if created.QuotasJSON == "" {
				created.QuotasJSON = "[]"
			}
			if err := tx.Create(&created).Error; err != nil {
				return err
			}
			cacheInvalidated = !created.ManualMode && created.FilterUnscraped
			saved = created
			return nil
		}
		if err != nil {
			return err
		}

		now := time.Now()
		nextVer := row.ConfigVersion + 1
		prevManual := row.ManualMode
		prevFilter := !row.ManualMode && row.AutoScrape && row.FilterUnscraped
		updates := map[string]any{
			"config_version": nextVer,
			"updated_at":     now,
		}
		if in.ManualMode != nil {
			updates["manual_mode"] = *in.ManualMode
			row.ManualMode = *in.ManualMode
		}
		if hasStrategyOrQuotas {
			updates["strategy"] = nextStrategy
			updates["quotas_json"] = quotasJSON
			row.Strategy = nextStrategy
			row.QuotasJSON = quotasJSON
		}
		if in.AutoSync != nil {
			if _, ok := bannerStrategies[strings.TrimSpace(row.Strategy)]; !ok {
				return bannerInputErr("当前采集站尚未设置有效的排序策略")
			}
			updates["auto_sync"] = *in.AutoSync
			row.AutoSync = *in.AutoSync
		}
		if in.AutoScrape != nil {
			updates["auto_scrape"] = *in.AutoScrape
			row.AutoScrape = *in.AutoScrape
			if !row.AutoScrape {
				updates["filter_unscraped"] = false
				row.FilterUnscraped = false
			}
		}
		if in.FilterUnscraped != nil {
			if *in.FilterUnscraped {
				if !row.AutoScrape {
					return bannerInputErr("请先开启排片后自动 TMDB 刮削")
				}
				if !tmdbReady {
					return bannerInputErr("请先在系统设置启用并配置 TMDB")
				}
			}
			nextFilter := row.AutoScrape && *in.FilterUnscraped
			updates["filter_unscraped"] = nextFilter
			row.FilterUnscraped = nextFilter
		}
		if err := tx.Model(&model.BannerQuickConfig{}).
			Where("source_id = ?", sourceID).
			Updates(updates).Error; err != nil {
			return err
		}
		row.ConfigVersion = nextVer
		row.UpdatedAt = now
		nextEffectiveFilter := !row.ManualMode && row.AutoScrape && row.FilterUnscraped
		cacheInvalidated = nextEffectiveFilter != prevFilter || row.ManualMode != prevManual
		saved = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	if cacheInvalidated {
		repobase.ClearIndexPageCache()
	}
	return decodeQuickConfigRow(saved), nil
}
