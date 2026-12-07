package shared

import (
	"sort"
	"strings"
	"sync"

	"server/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ftsTableReadyPools          sync.Map
	ftsStateReadyPools          sync.Map
	primaryStateTableReadyPools sync.Map
)

func hasCachedTable(tx *gorm.DB, cache *sync.Map, tableName string) bool {
	if tx == nil {
		return false
	}
	if tx.DryRun {
		return true
	}
	sqlDB, err := tx.DB()
	if err == nil && sqlDB != nil {
		if _, ok := cache.Load(sqlDB); ok {
			return true
		}
	}
	if !tx.Migrator().HasTable(tableName) {
		return false
	}
	if err == nil && sqlDB != nil {
		cache.Store(sqlDB, struct{}{})
	}
	return true
}

// HasFilmNameFTSTable 检查当前库是否已建 film_name_fts 伴生表。
func HasFilmNameFTSTable(tx *gorm.DB) bool {
	return hasCachedTable(tx, &ftsTableReadyPools, model.TableFilmNameFTS)
}

func hasFilmNameFTSStateTable(tx *gorm.DB) bool {
	return hasCachedTable(tx, &ftsStateReadyPools, model.TableFilmNameFTSState)
}

// HasPrimaryStateTable 检查当前库是否已建 primary_state 表（兼容局部测试库）。
func HasPrimaryStateTable(tx *gorm.DB) bool {
	return hasCachedTable(tx, &primaryStateTableReadyPools, model.TablePrimaryState)
}

// UpsertFilmNameFTSTx 在事务/连接中按主键增量同步 film_name_fts（未建表时安全跳过，兼容局部测试库）。
func UpsertFilmNameFTSTx(tx *gorm.DB, rows []model.FilmNameFTS) error {
	if len(rows) == 0 || !HasFilmNameFTSTable(tx) {
		return nil
	}
	byMid := make(map[int64]string, len(rows))
	for _, row := range rows {
		if row.Mid <= 0 {
			continue
		}
		byMid[row.Mid] = strings.TrimSpace(row.Name)
	}
	if len(byMid) == 0 {
		return nil
	}
	mids := make([]int64, 0, len(byMid))
	for mid := range byMid {
		mids = append(mids, mid)
	}
	sort.Slice(mids, func(i, j int) bool { return mids[i] < mids[j] })
	deduped := make([]model.FilmNameFTS, 0, len(mids))
	for _, mid := range mids {
		deduped = append(deduped, model.FilmNameFTS{
			Mid:  mid,
			Name: byMid[mid],
		})
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "mid"}},
		DoUpdates: clause.AssignmentColumns([]string{"name"}),
	}).CreateInBatches(&deduped, 500).Error
}

// DeleteFilmNameFTSTx 按 mid 增量移除已删影片对应的 film_name_fts 行。
func DeleteFilmNameFTSTx(tx *gorm.DB, mids []int64) error {
	if len(mids) == 0 || !HasFilmNameFTSTable(tx) {
		return nil
	}
	clean := make([]int64, 0, len(mids))
	seen := make(map[int64]struct{}, len(mids))
	for _, mid := range mids {
		if mid <= 0 {
			continue
		}
		if _, ok := seen[mid]; ok {
			continue
		}
		seen[mid] = struct{}{}
		clean = append(clean, mid)
	}
	if len(clean) == 0 {
		return nil
	}
	for i := 0; i < len(clean); i += 500 {
		end := min(i+500, len(clean))
		if err := tx.Where("mid IN ?", clean[i:end]).Delete(&model.FilmNameFTS{}).Error; err != nil {
			return err
		}
	}
	return nil
}

// IsFilmNameFTSBackfillReady 判断 film_name_fts 首次存量回填是否已标记就绪。
func IsFilmNameFTSBackfillReady(conn *gorm.DB) bool {
	if !HasFilmNameFTSTable(conn) || !hasFilmNameFTSStateTable(conn) {
		return false
	}
	var state model.FilmNameFTSState
	if err := conn.Select("ready").Where("id = ?", 1).Take(&state).Error; err != nil {
		return false
	}
	return state.Ready
}

// SaveFilmNameFTSBackfillState 写入回填断点水位与就绪状态。
func SaveFilmNameFTSBackfillState(conn *gorm.DB, lastMid int64, ready bool) error {
	if conn == nil || !hasFilmNameFTSStateTable(conn) {
		return nil
	}
	rec := model.FilmNameFTSState{
		Id:      1,
		LastMid: lastMid,
		Ready:   ready,
	}
	return conn.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"last_mid", "ready", "updated_at"}),
	}).Create(&rec).Error
}
