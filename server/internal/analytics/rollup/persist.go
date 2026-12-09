package rollup

import (
	"errors"

	"server/internal/analytics/enrich"
	"server/internal/analytics/types"
	"server/internal/infra/db"
	"server/internal/model"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PersistDaily 在事务内更新日汇总与排行榜单快照
func PersistDaily(stats model.AccessDailyStats, tops []model.AccessDailyTop) error {
	if db.Mdb == nil {
		return nil
	}
	return db.Mdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&stats).Error; err != nil {
			return err
		}
		if err := tx.Where("day = ?", stats.Day).Delete(&model.AccessDailyTop{}).Error; err != nil {
			return err
		}
		if len(tops) == 0 {
			return nil
		}
		return tx.CreateInBatches(&tops, 100).Error
	})
}

// LoadDailyStats 读取单日归档汇总
func LoadDailyStats(day string) (model.AccessDailyStats, bool, error) {
	var row model.AccessDailyStats
	if db.Mdb == nil {
		return row, false, errors.New("数据库未连接")
	}
	err := db.Mdb.Where("day = ?", day).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, false, nil
	}
	if err != nil {
		return row, false, err
	}
	return row, true, nil
}

// HasPersistedData 检查是否存在持久化分析记录，并返回已归档天数
func HasPersistedData() (bool, int64, error) {
	if db.Mdb == nil {
		return false, 0, errors.New("数据库未连接")
	}
	var count int64
	if err := db.Mdb.Model(&model.AccessDailyStats{}).Count(&count).Error; err != nil {
		return false, 0, err
	}
	if count > 0 {
		return true, count, nil
	}
	var topDays int64
	if err := db.Mdb.Model(&model.AccessDailyTop{}).Distinct("day").Count(&topDays).Error; err != nil {
		return false, 0, err
	}
	return topDays > 0, topDays, nil
}

func zsetToTopItems(pairs []redis.Z) []types.TopItem {
	items := make([]types.TopItem, 0, len(pairs))
	for _, p := range pairs {
		member, _ := p.Member.(string)
		if member == "" {
			continue
		}
		items = append(items, types.TopItem{Key: member, Count: int64(p.Score)})
	}
	return items
}

func topItemsToRows(day, kind string, items []types.TopItem) []model.AccessDailyTop {
	rows := make([]model.AccessDailyTop, 0, len(items))
	for i, it := range items {
		if i >= enrich.TopPersistLimit {
			break
		}
		rows = append(rows, model.AccessDailyTop{
			Day:      day,
			Kind:     kind,
			Rank:     i + 1,
			ItemKey:  it.Key,
			Count:    it.Count,
			Title:    it.Title,
			Category: it.Category,
			Poster:   it.Poster,
			Year:     it.Year,
		})
	}
	return rows
}
