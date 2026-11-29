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

// ErrBannerAutoSyncStale 自动/手动重排期间排片配置已变更或自动重排已被关闭，放弃本次落库。
var ErrBannerAutoSyncStale = errors.New("排片配置已变更，已放弃覆盖当前轮播")

// BannerAutoSyncGuard 异步重排落库前的乐观并发校验条件。
type BannerAutoSyncGuard struct {
	ExpectedStrategy string
	ExpectedVersion  int64
	RequireAutoSync  bool
}

// BannerQuickConfigView 返回给前端的轮播一键排片已保存配置。
type BannerQuickConfigView struct {
	Strategy      string        `json:"strategy"`
	Quotas        []BannerQuota `json:"quotas"`
	AutoSync      bool          `json:"autoSync"`
	ConfigVersion int64         `json:"-"`
	LastSyncedAt  *time.Time    `json:"lastSyncedAt,omitempty"`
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
		Strategy:      strings.TrimSpace(row.Strategy),
		Quotas:        quotas,
		AutoSync:      row.AutoSync,
		ConfigVersion: row.ConfigVersion,
		LastSyncedAt:  row.LastSyncedAt,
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

// ListAutoSyncBannerConfigs 列出所有开启采集后自动重新排片的站点配置。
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
		Where("auto_sync = ? AND strategy <> ?", true, "").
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
			AutoSync:      true,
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
		SourceId:      sourceID,
		Strategy:      cfg.Strategy,
		QuotasJSON:    string(quotasBytes),
		AutoSync:      cfg.AutoSync,
		ConfigVersion: nextVer,
		LastSyncedAt:  cfg.LastSyncedAt,
		UpdatedAt:     now,
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "source_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"strategy", "quotas_json", "auto_sync", "config_version", "last_synced_at", "updated_at"}),
	}).Create(&row).Error
}

// UpdateBannerQuickAutoSync 切换采集站轮播的采集后自动重排开关。
func UpdateBannerQuickAutoSync(ctx context.Context, sourceID string, autoSync bool) (*BannerQuickConfigView, error) {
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
	err = gdb.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockBannerSource(tx, sourceID); err != nil {
			return err
		}
		var row model.BannerQuickConfig
		if err := tx.Where("source_id = ?", sourceID).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return bannerInputErr("当前采集站尚未保存一键排片配置")
			}
			return err
		}
		if _, ok := bannerStrategies[strings.TrimSpace(row.Strategy)]; !ok {
			return bannerInputErr("当前采集站排片策略配置无效")
		}
		now := time.Now()
		nextVer := row.ConfigVersion + 1
		if err := tx.Model(&model.BannerQuickConfig{}).
			Where("source_id = ?", sourceID).
			Updates(map[string]any{
				"auto_sync":      autoSync,
				"config_version": nextVer,
				"updated_at":     now,
			}).Error; err != nil {
			return err
		}
		row.AutoSync = autoSync
		row.ConfigVersion = nextVer
		row.UpdatedAt = now
		saved = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return decodeQuickConfigRow(saved), nil
}

// ReplaceBannerSlotsWithConfig 整组替换指定采集站轮播，并可选同步持久化本次排片配置。
func ReplaceBannerSlotsWithConfig(sourceID, revision string, slots []model.BannerSlot, cfg *BannerQuickConfigView) error {
	bannerWriteMu.Lock()
	defer bannerWriteMu.Unlock()
	gdb, err := bannerDB()
	if err != nil {
		return err
	}
	err = gdb.Transaction(func(tx *gorm.DB) error {
		if err := lockBannerSource(tx, sourceID); err != nil {
			return err
		}
		current, err := listBannerSlotsTx(tx, sourceID)
		if err != nil {
			return err
		}
		if BannerRevision(current) != strings.TrimSpace(revision) {
			return ErrBannerRevisionConflict
		}
		if err := tx.Where("source_id = ?", sourceID).Delete(&model.BannerSlot{}).Error; err != nil {
			return err
		}
		if len(slots) > 0 {
			if err := tx.CreateInBatches(&slots, 200).Error; err != nil {
				if isDuplicateKeyErr(err) {
					return ErrBannerDuplicateFilm
				}
				return err
			}
		}
		if cfg != nil {
			if err := saveBannerQuickConfigTx(tx, sourceID, cfg); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		repobase.ClearIndexPageCache()
	}
	return err
}

// ReplaceBannerSlotsAuto 自动/手动同步重排轮播：保留已有同片自定义覆盖项，并刷新最近同步时间。
// 当提供 guard 时，在写事务内重校验排片配置未发生变化且仍满足自动同步条件（防外部耗时期间的并发覆盖）。
// 返回值 changed 表示实际轮播片单或顺序是否发生变化。
func ReplaceBannerSlotsAuto(ctx context.Context, sourceID string, slots []model.BannerSlot, syncedAt time.Time, guards ...*BannerAutoSyncGuard) (bool, error) {
	bannerWriteMu.Lock()
	defer bannerWriteMu.Unlock()
	gdb, err := bannerDB()
	if err != nil {
		return false, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var guard *BannerAutoSyncGuard
	if len(guards) > 0 {
		guard = guards[0]
	}
	sourceID = strings.TrimSpace(sourceID)
	slotsChanged := true
	err = gdb.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockBannerSource(tx, sourceID); err != nil {
			return err
		}
		if guard != nil {
			var curCfg model.BannerQuickConfig
			if err := tx.Where("source_id = ?", sourceID).First(&curCfg).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrBannerAutoSyncStale
				}
				return err
			}
			if guard.RequireAutoSync && !curCfg.AutoSync {
				return ErrBannerAutoSyncStale
			}
			if guard.ExpectedStrategy != "" && strings.TrimSpace(curCfg.Strategy) != guard.ExpectedStrategy {
				return ErrBannerAutoSyncStale
			}
			if guard.ExpectedVersion > 0 && curCfg.ConfigVersion != guard.ExpectedVersion {
				return ErrBannerAutoSyncStale
			}
		}
		existing, err := listBannerSlotsTx(tx, sourceID)
		if err != nil {
			return err
		}
		if sameBannerMidOrder(existing, slots) {
			slotsChanged = false
			return tx.Model(&model.BannerQuickConfig{}).
				Where("source_id = ?", sourceID).
				Updates(map[string]any{
					"last_synced_at": syncedAt,
					"updated_at":     syncedAt,
				}).Error
		}
		prevByMid := make(map[int64]model.BannerSlot, len(existing))
		for _, s := range existing {
			prevByMid[s.Mid] = s
		}
		for i := range slots {
			if prev, ok := prevByMid[slots[i].Mid]; ok {
				slots[i].ImageMode = prev.ImageMode
				slots[i].PosterOverride = prev.PosterOverride
				slots[i].BackdropOverride = prev.BackdropOverride
				slots[i].BlurbOverride = prev.BlurbOverride
				slots[i].ScoreOverride = prev.ScoreOverride
				slots[i].YearOverride = prev.YearOverride
				slots[i].TmdbID = prev.TmdbID
				model.SanitizeBannerSlot(&slots[i])
			}
		}
		if err := tx.Where("source_id = ?", sourceID).Delete(&model.BannerSlot{}).Error; err != nil {
			return err
		}
		if len(slots) > 0 {
			if err := tx.CreateInBatches(&slots, 200).Error; err != nil {
				if isDuplicateKeyErr(err) {
					return ErrBannerDuplicateFilm
				}
				return err
			}
		}
		return tx.Model(&model.BannerQuickConfig{}).
			Where("source_id = ?", sourceID).
			Updates(map[string]any{
				"last_synced_at": syncedAt,
				"updated_at":     syncedAt,
			}).Error
	})
	if err != nil {
		return false, err
	}
	if slotsChanged {
		repobase.ClearIndexPageCache()
	}
	return slotsChanged, nil
}

func sameBannerMidOrder(existing, next []model.BannerSlot) bool {
	if len(existing) != len(next) {
		return false
	}
	for i := range existing {
		if existing[i].Mid != next[i].Mid {
			return false
		}
	}
	return true
}
