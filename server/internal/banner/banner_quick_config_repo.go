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
	Strategy     string        `json:"strategy"`
	Quotas       []BannerQuota `json:"quotas"`
	AutoSync     bool          `json:"autoSync"`
	LastSyncedAt *time.Time    `json:"lastSyncedAt,omitempty"`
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
		Strategy:     strings.TrimSpace(row.Strategy),
		Quotas:       quotas,
		AutoSync:     row.AutoSync,
		LastSyncedAt: row.LastSyncedAt,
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
			SourceId:   sourceID,
			Strategy:   "douban",
			QuotasJSON: string(quotasBytes),
			AutoSync:   true,
			UpdatedAt:  time.Now(),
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

// ListAllBannerQuickConfigs 读取全部站点的轮播排片配置，用于配置备份导出。
func ListAllBannerQuickConfigs() ([]model.BannerQuickConfigBackup, error) {
	gdb, err := bannerDB()
	if err != nil {
		return nil, err
	}
	rows := make([]model.BannerQuickConfig, 0)
	if err := gdb.Order("source_id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]model.BannerQuickConfigBackup, 0, len(rows))
	for _, row := range rows {
		view := decodeQuickConfigRow(row)
		out = append(out, model.BannerQuickConfigBackup{
			SourceId: strings.TrimSpace(row.SourceId),
			Strategy: view.Strategy,
			Quotas:   view.Quotas,
			AutoSync: view.AutoSync,
		})
	}
	return out, nil
}

// ReplaceAllBannerBackup 用备份整体替换全部站点的轮播与排片配置。
func ReplaceAllBannerBackup(slots []model.BannerSlot, configs []model.BannerQuickConfigBackup) error {
	bannerWriteMu.Lock()
	defer bannerWriteMu.Unlock()
	gdb, err := bannerDB()
	if err != nil {
		return err
	}
	now := time.Now()
	rows := make([]model.BannerQuickConfig, 0, len(configs))
	for _, c := range configs {
		quotasBytes, err := json.Marshal(c.Quotas)
		if err != nil {
			return err
		}
		rows = append(rows, model.BannerQuickConfig{
			SourceId:   strings.TrimSpace(c.SourceId),
			Strategy:   strings.TrimSpace(c.Strategy),
			QuotasJSON: string(quotasBytes),
			AutoSync:   c.AutoSync,
			UpdatedAt:  now,
		})
	}
	err = gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.BannerSlot{}).Error; err != nil {
			return err
		}
		if len(slots) > 0 {
			if err := tx.CreateInBatches(&slots, 200).Error; err != nil {
				return err
			}
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.BannerQuickConfig{}).Error; err != nil {
			return err
		}
		if len(rows) > 0 {
			if err := tx.CreateInBatches(&rows, 200).Error; err != nil {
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

func saveBannerQuickConfigTx(tx *gorm.DB, sourceID string, cfg *BannerQuickConfigView) error {
	if cfg == nil {
		return nil
	}
	quotasBytes, err := json.Marshal(cfg.Quotas)
	if err != nil {
		return err
	}
	now := time.Now()
	row := model.BannerQuickConfig{
		SourceId:     strings.TrimSpace(sourceID),
		Strategy:     cfg.Strategy,
		QuotasJSON:   string(quotasBytes),
		AutoSync:     cfg.AutoSync,
		LastSyncedAt: cfg.LastSyncedAt,
		UpdatedAt:    now,
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "source_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"strategy", "quotas_json", "auto_sync", "last_synced_at", "updated_at"}),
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
		if err := tx.Model(&model.BannerQuickConfig{}).
			Where("source_id = ?", sourceID).
			Updates(map[string]any{
				"auto_sync":  autoSync,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}
		row.AutoSync = autoSync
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
// 返回值 changed 表示实际轮播片单或顺序是否发生变化。
func ReplaceBannerSlotsAuto(ctx context.Context, sourceID string, slots []model.BannerSlot, syncedAt time.Time) (bool, error) {
	bannerWriteMu.Lock()
	defer bannerWriteMu.Unlock()
	gdb, err := bannerDB()
	if err != nil {
		return false, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	sourceID = strings.TrimSpace(sourceID)
	slotsChanged := true
	err = gdb.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockBannerSource(tx, sourceID); err != nil {
			return err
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
