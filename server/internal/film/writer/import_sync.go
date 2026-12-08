package writer

import (
	"errors"
	"log"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"server/internal/film/shared"
	"server/internal/film/snapshot"
	"server/internal/model"
	"server/internal/sourcecatalog"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var lastCrossSyncIndexSkipLogUnix atomic.Int64

func firstEnabledCollectSourceID(sources []model.FilmSource) string {
	for _, s := range sources {
		id := strings.TrimSpace(s.Id)
		if s.State && id != "" && !sourcecatalog.IsSourceDeleting(id) {
			return id
		}
	}
	return ""
}

func primaryCollectSourceID(tx *gorm.DB, sources []model.FilmSource) (string, error) {
	// 直接在当前事务 tx 读取主站状态，兼顾与 CurrentPrimarySource() 一致并避免事务内二次建连或写库锁等待。
	if tx != nil && shared.HasPrimaryStateTable(tx) {
		var rec model.PrimaryState
		err := tx.Where("id = ?", 1).First(&rec).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", err
		}
		if err == nil {
			id := strings.TrimSpace(rec.PrimarySourceId)
			if id != "" {
				if sourcecatalog.IsSourceDeleting(id) {
					return "", nil
				}
				for _, s := range sources {
					if strings.TrimSpace(s.Id) == id {
						if !s.State {
							return "", nil
						}
						return id, nil
					}
				}
				var fs model.FilmSource
				fsErr := tx.Select("id, state").Where("id = ?", id).First(&fs).Error
				if fsErr != nil {
					if errors.Is(fsErr, gorm.ErrRecordNotFound) {
						return "", nil
					}
					return "", fsErr
				}
				if fs.State {
					return id, nil
				}
				return "", nil
			}
		}
	}
	return firstEnabledCollectSourceID(sources), nil
}

func buildSyncedPlaylists(mid int64, ownerSourceID string, lines []shared.CleanedPlayLine) []model.FilmSourcePlaylist {
	detail := model.MovieDetail{
		PlayFrom: make([]string, 0, len(lines)),
		PlayList: make([][]model.MovieUrlInfo, 0, len(lines)),
	}
	for _, line := range lines {
		detail.PlayFrom = append(detail.PlayFrom, line.GroupName)
		detail.PlayList = append(detail.PlayList, line.Links)
	}
	return buildPlaylistsFromDetail(mid, ownerSourceID, detail)
}

// syncCrossImportedFilmsTx 在原采集站批量/单片写库事务内，联动追更所有归属站点上开启了 import_auto_sync 的导入影片线路与备注（不受主站切换影响）。
func syncCrossImportedFilmsTx(
	tx *gorm.DB,
	originSource *model.FilmSource,
	originMids []int64,
	sources []model.FilmSource,
) (syncedMids []int64, notifyMids []int64, err error) {
	if tx == nil || originSource == nil || strings.TrimSpace(originSource.Id) == "" || len(originMids) == 0 {
		return nil, nil, nil
	}
	cleanOrigins := uniqueMIDs(originMids)
	if len(cleanOrigins) == 0 {
		return nil, nil, nil
	}

	knownSources := make(map[string]struct{}, len(sources))
	for _, s := range sources {
		if id := strings.TrimSpace(s.Id); id != "" {
			knownSources[id] = struct{}{}
		}
	}

	filmFrom := model.TableFilmIndex
	if tx.Dialector != nil && tx.Dialector.Name() == "mysql" {
		if !snapshot.TableIndexReady(tx, model.TableFilmIndex, model.FilmIndexImportOriginIndex) {
			nowUnix := time.Now().Unix()
			prev := lastCrossSyncIndexSkipLogUnix.Load()
			if nowUnix-prev >= 30 && lastCrossSyncIndexSkipLogUnix.CompareAndSwap(prev, nowUnix) {
				log.Printf("[CrossSource] MySQL 索引 %s 尚未就绪，暂存来源追更待索引完成后补追 source=%s origins=%d", model.FilmIndexImportOriginIndex, originSource.Id, len(cleanOrigins))
			}
			notePendingCrossSyncInContext(tx, originSource.Id, cleanOrigins)
			return nil, nil, nil
		}
		filmFrom += " USE INDEX (`" + model.FilmIndexImportOriginIndex + "`)"
	}

	var targets []model.FilmIndex
	if err := tx.Table(filmFrom).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("mid, first_source_id, import_source_id, import_source_mid, import_auto_sync, import_sync_lines").
		Where(
			"deleted_at IS NULL AND import_source_id = ? AND import_source_mid IN ? AND import_auto_sync = ?",
			originSource.Id, cleanOrigins, true,
		).
		Order("mid ASC").
		Find(&targets).Error; err != nil {
		return nil, nil, err
	}
	if len(targets) == 0 {
		return nil, nil, nil
	}

	var originRows []model.FilmSourcePlaylist
	if err := tx.Where("mid IN ? AND source_id = ? AND line_kind = ?", cleanOrigins, originSource.Id, model.LineKindPlay).
		Order("mid ASC, group_index ASC").
		Find(&originRows).Error; err != nil {
		return nil, nil, err
	}
	rowsByOrigin := make(map[int64][]model.FilmSourcePlaylist, len(cleanOrigins))
	for _, r := range originRows {
		rowsByOrigin[r.Mid] = append(rowsByOrigin[r.Mid], r)
	}

	changedMids := make([]int64, 0, len(targets))
	stampMids := make(map[int64]struct{}, len(targets))
	missingSources := make(map[string]struct{})
	for _, target := range targets {
		ownerSourceID := strings.TrimSpace(target.FirstSourceId)
		if target.Mid <= 0 || ownerSourceID == "" || ownerSourceID == originSource.Id {
			continue
		}
		if ownerSourceID != "manual" {
			if sourcecatalog.IsSourceDeleting(ownerSourceID) {
				continue
			}
			if _, dead := missingSources[ownerSourceID]; dead {
				continue
			}
			if _, ok := knownSources[ownerSourceID]; !ok {
				var exists int64
				if qErr := tx.Model(&model.FilmSource{}).Where("id = ?", ownerSourceID).Limit(1).Count(&exists).Error; qErr != nil {
					return nil, nil, qErr
				}
				if exists == 0 {
					missingSources[ownerSourceID] = struct{}{}
					continue
				}
				knownSources[ownerSourceID] = struct{}{}
			}
		}
		if !IsManualSourceFilm(tx, target.Mid, ownerSourceID, target.FirstSourceId) {
			continue
		}
		cleaned := shared.CleanSourcePlayRows(originSource, rowsByOrigin[target.ImportSourceMid])
		filtered := shared.FilterCleanedPlayLinesByNames(cleaned, shared.ParseImportSyncLinesJSON(target.ImportSyncLines))
		if len(filtered) == 0 {
			continue
		}
		newLines := buildSyncedPlaylists(target.Mid, ownerSourceID, filtered)
		linesChanged, playChanged, saveErr := saveStationPlaylistsTx(tx, target.Mid, ownerSourceID, newLines)
		if saveErr != nil {
			return nil, nil, saveErr
		}
		if !linesChanged {
			continue
		}
		changedMids = append(changedMids, target.Mid)
		if playChanged {
			stampMids[target.Mid] = struct{}{}
			notifyMids = append(notifyMids, target.Mid)
		}
	}
	if len(changedMids) == 0 {
		return nil, nil, nil
	}
	sort.Slice(changedMids, func(i, j int) bool { return changedMids[i] < changedMids[j] })
	if err := refreshRemarksAndPlaySummaryWithStampTx(tx, changedMids, stampMids, sources); err != nil {
		return nil, nil, err
	}
	if err := tx.Model(&model.FilmIndex{}).
		Where("mid IN ?", changedMids).
		Update("update_reason", "来源追更").Error; err != nil {
		return nil, nil, err
	}
	return changedMids, uniqueMIDs(notifyMids), nil
}

// SyncImportedFilmLinesResult 手动同步来源站线路的事务结果。
type SyncImportedFilmLinesResult struct {
	LinesUpdated bool
	Remarks      string
	LineCount    int
}

// SyncImportedFilmLinesTx 在事务内把选定清洗线路覆盖写入跨站导入的主站档案，并重算备注与播放摘要。
func SyncImportedFilmLinesTx(
	tx *gorm.DB,
	primaryID string,
	targetMid int64,
	lines []shared.CleanedPlayLine,
	syncLinesJSON *string,
	updateReason string,
	sources []model.FilmSource,
) (SyncImportedFilmLinesResult, error) {
	newLines := buildSyncedPlaylists(targetMid, primaryID, lines)
	linesChanged, playChanged, err := saveStationPlaylistsTx(tx, targetMid, primaryID, newLines)
	if err != nil {
		return SyncImportedFilmLinesResult{}, err
	}
	if linesChanged {
		var stampMids map[int64]struct{}
		if playChanged {
			stampMids = map[int64]struct{}{targetMid: {}}
		}
		if err := refreshRemarksAndPlaySummaryWithStampTx(tx, []int64{targetMid}, stampMids, sources); err != nil {
			return SyncImportedFilmLinesResult{}, err
		}
	}
	updates := map[string]any{
		"updated_at": time.Now(),
	}
	if strings.TrimSpace(updateReason) != "" && linesChanged {
		updates["update_reason"] = strings.TrimSpace(updateReason)
	}
	if syncLinesJSON != nil {
		updates["import_sync_lines"] = *syncLinesJSON
	}
	if len(updates) > 1 || syncLinesJSON != nil {
		if err := tx.Model(&model.FilmIndex{}).Where("mid = ?", targetMid).Updates(updates).Error; err != nil {
			return SyncImportedFilmLinesResult{}, err
		}
	}
	var refreshed model.FilmIndex
	if err := tx.Select("remarks").Where("mid = ?", targetMid).First(&refreshed).Error; err != nil {
		return SyncImportedFilmLinesResult{}, err
	}
	return SyncImportedFilmLinesResult{
		LinesUpdated: linesChanged,
		Remarks:      strings.TrimSpace(refreshed.Remarks),
		LineCount:    len(lines),
	}, nil
}
