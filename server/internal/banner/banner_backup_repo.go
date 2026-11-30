package banner

import (
	"encoding/json"
	"strings"
	"time"

	"server/internal/model"
	"server/internal/repobase"

	"gorm.io/gorm"
)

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
			SourceId:        strings.TrimSpace(row.SourceId),
			Strategy:        view.Strategy,
			Quotas:          view.Quotas,
			ManualMode:      view.ManualMode,
			AutoSync:        view.AutoSync,
			AutoScrape:      view.AutoScrape,
			FilterUnscraped: view.AutoScrape && view.FilterUnscraped,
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
			SourceId:        strings.TrimSpace(c.SourceId),
			Strategy:        strings.TrimSpace(c.Strategy),
			QuotasJSON:      string(quotasBytes),
			ManualMode:      c.ManualMode,
			AutoSync:        c.AutoSync,
			AutoScrape:      c.AutoScrape,
			FilterUnscraped: c.AutoScrape && c.FilterUnscraped,
			ConfigVersion:   1,
			UpdatedAt:       now,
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
