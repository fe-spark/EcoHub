package banner

import (
	"context"
	"errors"
	"strings"
	"time"

	"server/internal/model"
	"server/internal/repobase"

	"gorm.io/gorm"
)

// ErrBannerAutoSyncStale 自动/手动重排期间排片配置已变更或自动重排已被关闭，放弃本次落库。
var ErrBannerAutoSyncStale = errors.New("排片配置已变更，已放弃覆盖当前轮播")

// BannerAutoSyncGuard 异步重排落库前的乐观并发校验条件。
type BannerAutoSyncGuard struct {
	ExpectedStrategy string
	ExpectedVersion  int64
	RequireAutoSync  bool
	ResetSlots       bool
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
	cacheInvalidated := false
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
		resetSlots := guard != nil && guard.ResetSlots
		if !resetSlots && sameBannerMidOrder(existing, slots) {
			slotsChanged = false
			for i := range existing {
				if existing[i].TmdbID == 0 && slots[i].TmdbID > 0 {
					res := tx.Model(&model.BannerSlot{}).
						Where("id = ? AND tmdb_id = 0", existing[i].Id).
						Update("tmdb_id", slots[i].TmdbID)
					if res.Error != nil {
						return res.Error
					}
					if res.RowsAffected > 0 {
						cacheInvalidated = true
					}
				}
			}
			return tx.Model(&model.BannerQuickConfig{}).
				Where("source_id = ?", sourceID).
				Updates(map[string]any{
					"last_synced_at": syncedAt,
					"updated_at":     syncedAt,
				}).Error
		}
		if !resetSlots {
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
					if slots[i].TmdbID <= 0 {
						slots[i].TmdbID = prev.TmdbID
					}
					model.SanitizeBannerSlot(&slots[i])
				}
			}
		}
		cacheInvalidated = true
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
	if slotsChanged || cacheInvalidated {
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
