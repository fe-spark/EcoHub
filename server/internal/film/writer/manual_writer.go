package writer

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"server/internal/film/cache"
	"server/internal/film/shared"
	"server/internal/film/snapshot"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/sourcecatalog"
	"server/internal/taxonomy"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SaveDetailOptions struct {
	PublishSnapshot bool
	ImportSourceId  string
	ImportSourceMid int64
	ImportAutoSync  *bool
	ImportSyncLines string
	PreserveRemarks bool
	UpdateReason    string
}

// ClearFilmIndexCachesByPidSet 清理指定分类的搜索标签与列表缓存。
func ClearFilmIndexCachesByPidSet(pidSet map[int64]struct{}) {
	hasPid := false
	for pid := range pidSet {
		if pid > 0 {
			hasPid = true
			break
		}
	}
	if hasPid {
		snapshot.BumpSearchCacheVersion()
		cache.ClearAllSearchTagsCache()
	}
	cache.ClearProvideListCache()
}

func isFilmSearchTagFieldsChanged(oldInfo, newInfo model.FilmIndex) bool {
	return oldInfo.Pid != newInfo.Pid ||
		oldInfo.Cid != newInfo.Cid ||
		oldInfo.ClassTag != newInfo.ClassTag ||
		oldInfo.Area != newInfo.Area ||
		oldInfo.Language != newInfo.Language ||
		oldInfo.Year != newInfo.Year
}

func lockManualUpdate(source *model.FilmSource, existingFilm model.FilmIndex, detail model.MovieDetail) func() {
	held := make([]*sync.Mutex, 0, 8)
	keys := make([]string, 0, 8)
	if source != nil {
		keys = append(keys, peerMatchKeys(source, detail)...)
	}
	oldKeys := shared.BuildMovieMatchKeysWithCategory(existingFilm.DbId, existingFilm.Name, existingFilm.Pid)
	keys = append(keys, oldKeys...)

	for _, idx := range matchKeyLockIndexes(keys) {
		mu := &filmMatchKeyLocks[idx]
		mu.Lock()
		held = append(held, mu)
	}
	srcLockIDs := make([]string, 0, 2)
	if source != nil && strings.TrimSpace(source.Id) != "" {
		srcLockIDs = append(srcLockIDs, strings.TrimSpace(source.Id))
	}
	if ownerID := strings.TrimSpace(existingFilm.FirstSourceId); ownerID != "" && (len(srcLockIDs) == 0 || srcLockIDs[0] != ownerID) {
		srcLockIDs = append(srcLockIDs, ownerID)
	}
	sort.Strings(srcLockIDs)
	for _, sid := range srcLockIDs {
		mu := getSourceWriteLock(sid)
		mu.Lock()
		held = append(held, mu)
	}
	if existingFilm.Mid > 0 {
		mu := getFilmMidLock(existingFilm.Mid)
		mu.Lock()
		held = append(held, mu)
	}
	return func() {
		for i := len(held) - 1; i >= 0; i-- {
			held[i].Unlock()
		}
	}
}

// SaveDetail 后台单片手动保存/修改入口。
func SaveDetail(sourceID string, detail model.MovieDetail) error {
	_, err := SaveDetailWithOptions(sourceID, detail, SaveDetailOptions{PublishSnapshot: true})
	return err
}

// IsManualSourceFilm 判断影片在指定站点下是否由人工新建（首采为 manual，或仅存在人工负数 source_mid 映射而无采集正数映射）。
func IsManualSourceFilm(dbConn *gorm.DB, mid int64, sourceID, firstSourceID string) bool {
	if strings.TrimSpace(firstSourceID) == "manual" {
		return true
	}
	if dbConn == nil || mid <= 0 {
		return false
	}
	sid := strings.TrimSpace(sourceID)
	if sid == "" {
		return false
	}
	var manualCount int64
	if err := dbConn.Model(&model.MovieSourceMapping{}).
		Where("global_mid = ? AND source_id = ? AND source_mid < 0", mid, sid).
		Count(&manualCount).Error; err != nil || manualCount == 0 {
		return false
	}
	var collectedCount int64
	if err := dbConn.Model(&model.MovieSourceMapping{}).
		Where("global_mid = ? AND source_id = ? AND source_mid > 0", mid, sid).
		Count(&collectedCount).Error; err != nil {
		return false
	}
	return collectedCount == 0
}

// SaveDetailWithOptions 支持控制快照发布的单片保存入口（TMDB应用等场景）。
func SaveDetailWithOptions(sourceID string, detail model.MovieDetail, opts SaveDetailOptions) (int64, error) {
	source := sourcecatalog.FindCollectSourceById(sourceID)
	if source == nil {
		source = &model.FilmSource{Id: sourceID, Name: sourceID, State: true}
	}

	var existingFilm model.FilmIndex
	isManualUpdate := false
	if detail.Id > 0 {
		err := db.Mdb.Where("mid = ?", detail.Id).First(&existingFilm).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return 0, errors.New("影片不存在或已被删除")
			}
			return 0, err
		}
		if existingFilm.Mid <= 0 {
			return 0, errors.New("影片不存在或已被删除")
		}
		isManualUpdate = true
	}

	var mid int64
	if isManualUpdate {
		mid = existingFilm.Mid
		var updatedFilm model.FilmIndex
		unlock := lockManualUpdate(source, existingFilm, detail)
		defer unlock()
		err := db.Mdb.Transaction(func(tx *gorm.DB) error {
			// 在行锁与写锁保护下重读最新档案，防止与并发 TMDB 刮削/采集写回/删片产生 TOCTOU 丢失更新或孤儿线路。
			var freshFilm model.FilmIndex
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("mid = ?", mid).First(&freshFilm).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return errors.New("影片不存在或已被删除")
				}
				return err
			}
			existingFilm = freshFilm

			categoryVersion := taxonomy.GetCategoryVersion()
			ruleVersion := taxonomy.GetRuleVersion()
			if detail.Pid <= 0 && existingFilm.Pid > 0 {
				detail.Pid = existingFilm.Pid
			}
			if detail.Cid <= 0 && existingFilm.Cid > 0 {
				detail.Cid = existingFilm.Cid
			}
			if detail.CName == "" && existingFilm.CName != "" {
				detail.CName = existingFilm.CName
			}
			fi, err := ConvertFilmIndex(sourceID, detail, categoryVersion, ruleVersion)
			if err != nil {
				return err
			}
			fi.Mid = mid
			fi.FirstSourceId = existingFilm.FirstSourceId
			if fi.FirstSourceId == "" {
				fi.FirstSourceId = sourceID
			}

			if strings.TrimSpace(fi.Blurb) == "" {
				fi.Blurb = strings.TrimSpace(fi.Content)
			}
			locks := existingFilm.LockedFields
			if detail.IsCustomPicture {
				if strings.TrimSpace(detail.CustomPicture) == "" && strings.TrimSpace(detail.Picture) != "" {
					detail.CustomPicture = strings.TrimSpace(detail.Picture)
				}
				fi.CustomPicture = detail.CustomPicture
				fi.CustomPictureSlide = detail.CustomPictureSlide
				fi.IsCustomPicture = true
				if strings.TrimSpace(fi.Picture) == "" {
					fi.Picture = existingFilm.Picture
				}
				locks = model.MergeLocks(locks, model.LockPoster)
				if strings.TrimSpace(fi.CustomPictureSlide) != "" {
					locks = model.MergeLocks(locks, model.LockBackdrop)
				} else {
					locks = model.DropLocks(locks, model.LockBackdrop)
				}
			} else {
				fi.CustomPicture = ""
				fi.CustomPictureSlide = ""
				fi.IsCustomPicture = false
				if strings.TrimSpace(fi.Picture) == "" {
					fi.Picture = existingFilm.Picture
				}
				if strings.TrimSpace(fi.PictureSlide) == "" {
					fi.PictureSlide = existingFilm.PictureSlide
				}
				locks = model.DropLocks(locks, model.LockPoster, model.LockBackdrop)
			}

			updateCols := map[string]interface{}{
				"cid":                  fi.Cid,
				"pid":                  fi.Pid,
				"root_category_key":    fi.RootCategoryKey,
				"category_key":         fi.CategoryKey,
				"original_category":    fi.OriginalCategory,
				"name":                 fi.Name,
				"sub_title":            fi.SubTitle,
				"c_name":               fi.CName,
				"class_tag":            fi.ClassTag,
				"series_key":           fi.SeriesKey,
				"area":                 fi.Area,
				"language":             fi.Language,
				"year":                 fi.Year,
				"initial":              fi.Initial,
				"score":                fi.Score,
				"hits":                 fi.Hits,
				"state":                fi.State,
				"remarks":              fi.Remarks,
				"db_id":                fi.DbId,
				"picture":              fi.Picture,
				"picture_slide":        fi.PictureSlide,
				"custom_picture":       fi.CustomPicture,
				"custom_picture_slide": fi.CustomPictureSlide,
				"is_custom_picture":    fi.IsCustomPicture,
				"locked_fields":        locks,
				"actor":                fi.Actor,
				"director":             fi.Director,
				"writer":               fi.Writer,
				"blurb":                fi.Blurb,
				"content":              fi.Content,
				"release_date":         firstISOReleaseDate(fi.ReleaseDate),
				"update_reason":        "后台修改",
				"update_stamp":         time.Now().Unix(),
			}
			if opts.ImportAutoSync != nil && strings.TrimSpace(existingFilm.ImportSourceId) != "" {
				updateCols["import_auto_sync"] = *opts.ImportAutoSync
			}
			res := tx.Model(&model.FilmIndex{}).Where("mid = ?", mid).Updates(updateCols)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return errors.New("影片不存在或已被删除")
			}
			if strings.TrimSpace(fi.Name) != strings.TrimSpace(existingFilm.Name) {
				if err := shared.UpsertFilmNameFTSTx(tx, []model.FilmNameFTS{{Mid: mid, Name: fi.Name}}); err != nil {
					return err
				}
			}

			// 播放资源保存：仅自建影片允许更新/清空播放线路，采集入库影片禁止覆盖采集站线路。
			// 历史自建影片（first_source_id="manual"）沿用 "manual" 归属，避免把新线路误写入当前采集主站。
			ownerSourceID := strings.TrimSpace(sourceID)
			if strings.TrimSpace(existingFilm.FirstSourceId) == "manual" {
				ownerSourceID = "manual"
			}
			if ownerSourceID == "" {
				ownerSourceID = strings.TrimSpace(existingFilm.FirstSourceId)
			}
			if ownerSourceID == "" {
				ownerSourceID = "manual"
			}
			keepAutoSyncLocked := strings.TrimSpace(existingFilm.ImportSourceId) != "" &&
				opts.ImportAutoSync != nil && *opts.ImportAutoSync
			reEnabledAutoSync := keepAutoSyncLocked && !existingFilm.ImportAutoSync && existingFilm.ImportSourceMid > 0
			if reEnabledAutoSync && IsManualSourceFilm(tx, mid, ownerSourceID, existingFilm.FirstSourceId) {
				if originSrc := sourcecatalog.FindCollectSourceById(strings.TrimSpace(existingFilm.ImportSourceId)); originSrc != nil && originSrc.State {
					var originRows []model.FilmSourcePlaylist
					if err := tx.Where("mid = ? AND source_id = ? AND line_kind = ?", existingFilm.ImportSourceMid, originSrc.Id, model.LineKindPlay).
						Order("group_index ASC").
						Find(&originRows).Error; err != nil {
						return err
					}
					cleaned := shared.CleanSourcePlayRows(originSrc, originRows)
					filterNames := shared.ParseImportSyncLinesJSON(existingFilm.ImportSyncLines)
					filtered := shared.FilterCleanedPlayLinesByNames(cleaned, filterNames)
					if len(filtered) > 0 {
						sources := sourcecatalog.GetCollectSourceListTx(tx)
						if _, syncErr := SyncImportedFilmLinesTx(tx, ownerSourceID, mid, filtered, nil, "来源追更", sources); syncErr != nil {
							return syncErr
						}
					}
				}
			} else if !keepAutoSyncLocked &&
				(len(detail.PlayList) > 0 || detail.ManualLinesUpdate) &&
				IsManualSourceFilm(tx, mid, ownerSourceID, existingFilm.FirstSourceId) {
				if !shared.HasPlayableLinks(detail) {
					return errors.New("影片必须包含至少一条有效播放链接")
				}
				newLines := buildPlaylistsFromDetail(mid, ownerSourceID, detail)
				linesChanged, _, err := saveStationPlaylistsTx(tx, mid, ownerSourceID, newLines)
				if err != nil {
					return err
				}
				if linesChanged {
					if err := refreshRemarksAndPlaySummaryTx(tx, mid); err != nil {
						return err
					}
					if strings.TrimSpace(existingFilm.ImportSourceId) != "" && opts.ImportAutoSync == nil && existingFilm.ImportAutoSync {
						if err := tx.Model(&model.FilmIndex{}).Where("mid = ?", mid).Update("import_auto_sync", false).Error; err != nil {
							return err
						}
					}
				}
			}

			pid := fi.Pid
			if pid <= 0 {
				pid = detail.RawPid
			}
			allKeys := shared.BuildMovieMatchKeysWithCategory(detail.DbId, detail.Name, pid)
			if len(allKeys) > 0 {
				if err := tx.Where("mid = ?", mid).Delete(&model.MovieMatchKey{}).Error; err != nil {
					return err
				}
				mks := make([]model.MovieMatchKey, 0, len(allKeys))
				for _, k := range allKeys {
					mks = append(mks, model.MovieMatchKey{Mid: mid, MatchKey: k})
				}
				if err := tx.Create(&mks).Error; err != nil {
					return err
				}
			}

			updatedFilm = fi
			return nil
		})
		if err != nil {
			return 0, err
		}
		if isFilmSearchTagFieldsChanged(existingFilm, updatedFilm) {
			_ = UpsertDynamicSearchTags(updatedFilm)
		}
		ClearFilmIndexCachesByPidSet(map[int64]struct{}{existingFilm.Pid: {}, updatedFilm.Pid: {}})
	} else {
		if !shared.HasPlayableLinks(detail) {
			return 0, errors.New("影片必须包含至少一条有效播放链接")
		}
		var err error
		mid, _, _, err = saveSinglePeerDetailWithOptionsSynced(source, detail, opts)
		if err != nil {
			return 0, err
		}
	}

	if opts.PublishSnapshot && mid > 0 {
		_, _, _ = snapshot.UpsertActiveSnapshotsByMids(mid)
	}

	return mid, nil
}
