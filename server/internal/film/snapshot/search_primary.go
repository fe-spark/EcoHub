package snapshot

import (
	"sort"
	"strings"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/sourcecatalog"
	"server/internal/utils"
)

// currentPrimarySourceID 当前主站。没有已启用采集站时为空。
func currentPrimarySourceID() string {
	return sourcecatalog.CurrentPrimaryID()
}

func indexMatches(cur *filmSearchMetaIndex, version, primary string) bool {
	return cur != nil && cur.Version != "" && cur.Version == version && cur.PrimaryID == primary
}

// DropPrimarySearchIndex 立刻丢掉内存里的检索索引。切换主站时先调用，避免防抖期间继续占用上一站。
func DropPrimarySearchIndex() {
	activeFilmSearchMetasMu.Lock()
	activeFilmSearchMetas.Store(nil)
	activeFilmSearchMetasMu.Unlock()
}

// EnsurePrimarySearchIndex 索引被丢掉又没有装上新主站时补建。已经有索引则不动。
func EnsurePrimarySearchIndex() error {
	if activeFilmSearchMetas.Load() != nil || currentPrimarySourceID() == "" || db.Mdb == nil {
		return nil
	}
	return RebuildPrimarySearchIndex()
}

// RebuildPrimarySearchIndex 丢掉当前索引，只装当前主站。若当前主站索引已就绪则复用。
func RebuildPrimarySearchIndex() error {
	version := currentSearchIndexVersion()
	if strings.TrimSpace(version) == "" || db.Mdb == nil {
		return ErrSearchIndexMissing
	}
	primary := currentPrimarySourceID()
	if cur := activeFilmSearchMetas.Load(); indexMatches(cur, version, primary) {
		return nil
	}
	activeFilmSearchMetasMu.Lock()
	activeFilmSearchMetas.Store(nil)
	activeFilmSearchMetasMu.Unlock()
	_, err := buildAndStoreFilmSearchMetaIndex(version)
	return err
}

// PrimarySearchMIDs 只留下查到且属于当前主站的影片编号。
// 没有主站、或库里没有这行、或所属站不是主站时都不留下。
// 数据库未连接时无法判断所属站，原样返回，避免测试里的封口队列被清空。
// 查询失败返回 error。写入检索索引前必须再用这次结果过滤；失败则放弃写入，不点查未过滤编号，也不因此全表重建。
func PrimarySearchMIDs(mids []int64) ([]int64, error) {
	_, kept, err := PrimarySearchMIDsWithSource(mids)
	return kept, err
}

// PrimarySearchMIDsWithSource 过滤出属于当前主站的影片编号，并同时返回过滤时使用的主站 ID。
func PrimarySearchMIDsWithSource(mids []int64) (string, []int64, error) {
	if len(mids) == 0 {
		return currentPrimarySourceID(), nil, nil
	}
	if db.Mdb == nil {
		return "", append([]int64(nil), mids...), nil
	}
	primary := currentPrimarySourceID()
	if primary == "" {
		return "", nil, nil
	}
	const batchSize = 2500
	owned := make(map[int64]string, len(mids))
	for i := 0; i < len(mids); i += batchSize {
		end := i + batchSize
		if end > len(mids) {
			end = len(mids)
		}
		var rows []struct {
			Mid           int64
			FirstSourceId string
		}
		if err := db.Mdb.Model(&model.FilmIndex{}).
			Select("mid, first_source_id").
			Where("mid IN ?", mids[i:end]).
			Find(&rows).Error; err != nil {
			return "", nil, err
		}
		for _, row := range rows {
			owned[row.Mid] = strings.TrimSpace(row.FirstSourceId)
		}
	}
	kept := make([]int64, 0, len(mids))
	for _, mid := range mids {
		src, ok := owned[mid]
		if !ok || src != primary {
			continue
		}
		kept = append(kept, mid)
	}
	return primary, kept, nil
}

// StreamPrimarySourceFilmMids 当主站内存索引就绪时，按 mid 降序游标流式检索主站可播影片 mid。
func StreamPrimarySourceFilmMids(sourceID, keyword string, cursor int64, limit int) (mids []int64, hasMore bool, nextCursor int64, ok bool) {
	sourceID = strings.TrimSpace(sourceID)
	keyword = strings.TrimSpace(keyword)
	if sourceID == "" || limit <= 0 {
		return nil, false, 0, false
	}
	idx := activeFilmSearchMetas.Load()
	if idx == nil || len(idx.Items) == 0 || idx.PrimaryID != sourceID || idx.PrimaryID != currentPrimarySourceID() {
		return nil, false, 0, false
	}

	byMidDesc := func(a, b *FilmSearchMeta) bool {
		return a.Mid > b.Mid
	}
	need := limit + 1
	top := make([]*FilmSearchMeta, 0, need)

	if keyword == "" {
		for _, meta := range idx.Items {
			if meta == nil || meta.Mid <= 0 || !meta.HasPlaySource(sourceID) {
				continue
			}
			if cursor > 0 && meta.Mid >= cursor {
				continue
			}
			top = pushBoundedTopMeta(top, meta, need, byMidDesc)
		}
	} else {
		q := utils.BuildQueryContext(keyword)
		if q.CleanKey == "" {
			return nil, false, 0, false
		}
		var (
			positions []int32
			narrowed  bool
		)
		if idx.SearchPosts != nil {
			positions, narrowed = idx.SearchPosts.lookup(q)
		}
		matchAndPush := func(meta *FilmSearchMeta) {
			if meta == nil || meta.Mid <= 0 || !meta.HasPlaySource(sourceID) {
				return
			}
			if cursor > 0 && meta.Mid >= cursor {
				return
			}
			if utils.ScoreFilmMatch(meta.Item, q) <= 0 {
				return
			}
			top = pushBoundedTopMeta(top, meta, need, byMidDesc)
		}
		if narrowed {
			for _, pos := range positions {
				p := int(pos)
				if p >= 0 && p < len(idx.Items) {
					matchAndPush(idx.Items[p])
				}
			}
		} else {
			// 单 ASCII 字符等未窄化场景直接遍历内存索引全匹配，避免退回 SQL 前缀匹配漏召回。
			for _, meta := range idx.Items {
				matchAndPush(meta)
			}
		}
	}

	if len(top) == 0 {
		return []int64{}, false, 0, true
	}
	sort.Slice(top, func(i, j int) bool {
		return byMidDesc(top[i], top[j])
	})
	if len(top) > limit {
		hasMore = true
		top = top[:limit]
	}
	mids = make([]int64, len(top))
	for i, meta := range top {
		mids[i] = meta.Mid
	}
	if hasMore && len(mids) > 0 {
		nextCursor = mids[len(mids)-1]
	}
	return mids, hasMore, nextCursor, true
}
