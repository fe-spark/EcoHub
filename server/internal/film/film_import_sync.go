package film

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"server/internal/film/shared"
	"server/internal/film/snapshot"
	"server/internal/film/writer"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/sourcecatalog"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OnRefreshOriginSourceFilm 从来源站上游拉取指定单片最新数据并更新来源站库，由 bootstrap.Wire() 注入。
var OnRefreshOriginSourceFilm func(ctx context.Context, sourceID string, upstreamSourceMid int64) error

// FilmImportSyncReq 手动从来源站同步导入影片播放线路的请求体。
type FilmImportSyncReq struct {
	ExpectedPrimaryId  string   `json:"expectedPrimaryId"`
	Mid                int64    `json:"mid"`
	RefreshOrigin      *bool    `json:"refreshOrigin"`
	SelectedGroupNames []string `json:"selectedGroupNames"`
}

// FilmImportSyncResp 手动同步结果。
type FilmImportSyncResp struct {
	Mid          int64  `json:"mid"`
	Synced       bool   `json:"synced"`
	LinesUpdated bool   `json:"linesUpdated"`
	Remarks      string `json:"remarks"`
	LineCount    int    `json:"lineCount"`
}

// SyncImportedFilm 手动从原采集站同步最新播放线路到已导入主站档案。
func (s *FilmService) SyncImportedFilm(ctx context.Context, req FilmImportSyncReq) (FilmImportSyncResp, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if db.Mdb == nil {
		return FilmImportSyncResp{}, ErrDatabaseUnavailable
	}
	expectedPrimary := strings.TrimSpace(req.ExpectedPrimaryId)
	if expectedPrimary == "" {
		return FilmImportSyncResp{}, sourcecatalog.ErrPrimaryMismatch
	}
	primary := sourcecatalog.CurrentPrimarySource()
	if primary == nil {
		return FilmImportSyncResp{}, errors.New("暂无主站，无法同步影片")
	}
	if expectedPrimary != primary.Id {
		return FilmImportSyncResp{}, sourcecatalog.ErrPrimaryMismatch
	}
	if req.Mid <= 0 {
		return FilmImportSyncResp{}, errors.New("影片 ID 无效")
	}

	filmRow, err := FindFilmIndex(req.Mid)
	if err != nil || filmRow.Mid <= 0 {
		return FilmImportSyncResp{}, errors.New("影片不存在或已被删除")
	}
	if strings.TrimSpace(filmRow.FirstSourceId) != primary.Id {
		return FilmImportSyncResp{}, sourcecatalog.ErrPrimaryMismatch
	}
	originSourceID := strings.TrimSpace(filmRow.ImportSourceId)
	if originSourceID == "" || filmRow.ImportSourceMid <= 0 {
		return FilmImportSyncResp{}, errors.New("该影片非跨站导入档案，无法从来源站同步")
	}

	src, err := validateImportSource(originSourceID)
	if err != nil {
		return FilmImportSyncResp{}, err
	}

	refreshOrigin := req.RefreshOrigin == nil || *req.RefreshOrigin
	var preSyncSig string
	if refreshOrigin && OnRefreshOriginSourceFilm != nil {
		preSyncSig = loadPlaySignature(db.Mdb.WithContext(ctx), req.Mid, primary.Id)
		var mapping model.MovieSourceMapping
		mapErr := db.Mdb.WithContext(ctx).
			Select("source_mid").
			Where("global_mid = ? AND source_id = ? AND source_mid > 0", filmRow.ImportSourceMid, src.Id).
			First(&mapping).Error
		if errors.Is(mapErr, gorm.ErrRecordNotFound) || (mapErr == nil && mapping.SourceMid <= 0) {
			return FilmImportSyncResp{}, errors.New("未找到来源站影片映射")
		}
		if mapErr != nil {
			return FilmImportSyncResp{}, mapErr
		}
		if refreshErr := OnRefreshOriginSourceFilm(ctx, src.Id, mapping.SourceMid); refreshErr != nil {
			return FilmImportSyncResp{}, refreshErr
		}
	}

	var syncRes writer.SyncImportedFilmLinesResult
	var targetPid int64
	err = snapshot.WithPrimaryMutation(func(_ bool) error {
		curPrimary := sourcecatalog.CurrentPrimarySource()
		if curPrimary == nil || curPrimary.Id != expectedPrimary {
			return sourcecatalog.ErrPrimaryMismatch
		}
		return db.Mdb.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var lockedRow model.FilmIndex
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("deleted_at IS NULL AND mid = ?", req.Mid).
				First(&lockedRow).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return errors.New("影片不存在或已被删除")
				}
				return err
			}
			if strings.TrimSpace(lockedRow.FirstSourceId) != curPrimary.Id {
				return sourcecatalog.ErrPrimaryMismatch
			}
			if !writer.IsManualSourceFilm(tx, lockedRow.Mid, curPrimary.Id, lockedRow.FirstSourceId) {
				return errors.New("该影片已绑定主站采集源，不支持覆盖同步")
			}
			targetPid = lockedRow.Pid

			var originRows []model.FilmSourcePlaylist
			if err := tx.Where("mid = ? AND source_id = ? AND line_kind = ?", lockedRow.ImportSourceMid, src.Id, model.LineKindPlay).
				Order("group_index ASC").
				Find(&originRows).Error; err != nil {
				return err
			}
			cleaned := shared.CleanSourcePlayRows(src, originRows)
			if len(cleaned) == 0 {
				return errors.New("来源站暂无可用播放线路")
			}

			var syncLinesJSON *string
			filterNames := shared.ParseImportSyncLinesJSON(lockedRow.ImportSyncLines)
			if len(req.SelectedGroupNames) > 0 {
				encoded := shared.BuildImportSyncLinesJSON(req.SelectedGroupNames)
				if len([]rune(encoded)) > shared.MaxImportSyncLinesRunes {
					return errors.New("所选追更线路名称过长，请减少勾选数量")
				}
				syncLinesJSON = &encoded
				filterNames = shared.ParseImportSyncLinesJSON(encoded)
			}
			filtered := shared.FilterCleanedPlayLinesByNames(cleaned, filterNames)
			if len(filtered) == 0 {
				return errors.New("来源站暂无匹配的播放线路")
			}

			sources := sourcecatalog.GetCollectSourceListTx(tx)
			res, syncErr := writer.SyncImportedFilmLinesTx(
				tx,
				curPrimary.Id,
				lockedRow.Mid,
				filtered,
				syncLinesJSON,
				"手动同步来源",
				sources,
			)
			if syncErr != nil {
				return syncErr
			}
			// 若 OnRefreshOriginSourceFilm 已先行通过自动追更把新集数写入主站，此处比对同步前后签名以识别本次确实发生了更新。
			if !res.LinesUpdated && preSyncSig != "" {
				postSyncSig := loadPlaySignature(tx, lockedRow.Mid, curPrimary.Id)
				if postSyncSig != preSyncSig {
					res.LinesUpdated = true
					if err := tx.Model(&model.FilmIndex{}).
						Where("mid = ?", lockedRow.Mid).
						Update("update_reason", "手动同步来源").Error; err != nil {
						return err
					}
				}
			}
			syncRes = res
			return nil
		})
	})
	if err != nil {
		return FilmImportSyncResp{}, err
	}

	if syncRes.LinesUpdated {
		_, _, _ = snapshot.UpsertActiveSnapshotsByMids(req.Mid)
		if targetPid > 0 {
			writer.ClearFilmIndexCachesByPidSet(map[int64]struct{}{targetPid: {}})
		}
		snapshot.FlushSnapshotCacheInvalidation()
	}

	return FilmImportSyncResp{
		Mid:          req.Mid,
		Synced:       true,
		LinesUpdated: syncRes.LinesUpdated,
		Remarks:      syncRes.Remarks,
		LineCount:    syncRes.LineCount,
	}, nil
}

func loadPlaySignature(conn *gorm.DB, mid int64, sourceID string) string {
	if conn == nil || mid <= 0 || sourceID == "" {
		return ""
	}
	var rows []model.FilmSourcePlaylist
	if err := conn.Select("group_index", "group_name", "content_hash").
		Where("mid = ? AND source_id = ? AND line_kind = ?", mid, sourceID, model.LineKindPlay).
		Order("group_index ASC").
		Find(&rows).Error; err != nil {
		return ""
	}
	var b strings.Builder
	b.WriteByte('[')
	for _, r := range rows {
		fmt.Fprintf(&b, "%d:%s:%s|", r.GroupIndex, r.GroupName, r.ContentHash)
	}
	return b.String()
}
