package writer

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"sync"

	"server/internal/film/snapshot"
	"server/internal/model"
	"server/internal/sourcecatalog"

	"gorm.io/gorm"
)

type pendingCrossSyncCollector struct {
	mu      sync.Mutex
	origins map[string]map[int64]struct{}
}

type pendingCrossSyncContextKey struct{}

var (
	pendingCrossSyncMu      sync.Mutex
	pendingCrossSyncOrigins = make(map[string]map[int64]struct{})
)

func withPendingCrossSyncCollector(ctx context.Context) (context.Context, *pendingCrossSyncCollector) {
	if ctx == nil {
		ctx = context.Background()
	}
	collector := &pendingCrossSyncCollector{}
	return context.WithValue(ctx, pendingCrossSyncContextKey{}, collector), collector
}

func (c *pendingCrossSyncCollector) reset() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.origins = nil
	c.mu.Unlock()
}

func (c *pendingCrossSyncCollector) record(sourceID string, mids []int64) {
	if c == nil || sourceID == "" || len(mids) == 0 {
		return
	}
	c.mu.Lock()
	if c.origins == nil {
		c.origins = make(map[string]map[int64]struct{})
	}
	set := c.origins[sourceID]
	if set == nil {
		set = make(map[int64]struct{}, len(mids))
		c.origins[sourceID] = set
	}
	for _, mid := range mids {
		if mid > 0 {
			set[mid] = struct{}{}
		}
	}
	c.mu.Unlock()
}

func (c *pendingCrossSyncCollector) snapshotAndClear() map[string][]int64 {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.origins) == 0 {
		return nil
	}
	out := make(map[string][]int64, len(c.origins))
	for srcID, set := range c.origins {
		mids := make([]int64, 0, len(set))
		for mid := range set {
			mids = append(mids, mid)
		}
		sort.Slice(mids, func(i, j int) bool { return mids[i] < mids[j] })
		out[srcID] = mids
	}
	c.origins = nil
	return out
}

func enqueuePendingCrossSyncMap(items map[string][]int64) {
	if len(items) == 0 {
		return
	}
	pendingCrossSyncMu.Lock()
	defer pendingCrossSyncMu.Unlock()
	for srcID, mids := range items {
		srcID = strings.TrimSpace(srcID)
		if srcID == "" || len(mids) == 0 {
			continue
		}
		set := pendingCrossSyncOrigins[srcID]
		if set == nil {
			set = make(map[int64]struct{}, len(mids))
			pendingCrossSyncOrigins[srcID] = set
		}
		for _, mid := range mids {
			if mid > 0 {
				set[mid] = struct{}{}
			}
		}
	}
}

func drainPendingCrossSync() map[string][]int64 {
	pendingCrossSyncMu.Lock()
	defer pendingCrossSyncMu.Unlock()
	if len(pendingCrossSyncOrigins) == 0 {
		return nil
	}
	out := make(map[string][]int64, len(pendingCrossSyncOrigins))
	for srcID, set := range pendingCrossSyncOrigins {
		mids := make([]int64, 0, len(set))
		for mid := range set {
			mids = append(mids, mid)
		}
		sort.Slice(mids, func(i, j int) bool { return mids[i] < mids[j] })
		out[srcID] = mids
	}
	pendingCrossSyncOrigins = make(map[string]map[int64]struct{})
	return out
}

// ClearPendingCrossSyncBySource 移除指定来源站待补追队列中的暂存记录（用于删站或清库）。
func ClearPendingCrossSyncBySource(sourceID string) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return
	}
	pendingCrossSyncMu.Lock()
	delete(pendingCrossSyncOrigins, sourceID)
	pendingCrossSyncMu.Unlock()
}

func notePendingCrossSyncInContext(tx *gorm.DB, sourceID string, mids []int64) {
	if tx == nil || tx.Statement == nil || tx.Statement.Context == nil {
		return
	}
	collector, _ := tx.Statement.Context.Value(pendingCrossSyncContextKey{}).(*pendingCrossSyncCollector)
	collector.record(sourceID, mids)
}

func runCrossSyncTx(ctx context.Context, gdb *gorm.DB, fn func(tx *gorm.DB) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	conn := gdb.WithContext(ctx)
	if conn.Dialector != nil && conn.Dialector.Name() == "mysql" {
		return conn.Transaction(fn, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	}
	return conn.Transaction(fn)
}

func flushCommittedCrossSyncIfNeeded(ctx context.Context, gdb *gorm.DB, collector *pendingCrossSyncCollector) (syncedMids []int64, notifyMids []int64, err error) {
	items := collector.snapshotAndClear()
	if len(items) == 0 {
		return nil, nil, nil
	}
	enqueuePendingCrossSyncMap(items)
	if gdb == nil {
		return nil, nil, nil
	}
	if gdb.Dialector != nil && gdb.Dialector.Name() == "mysql" &&
		!snapshot.TableIndexReady(gdb, model.TableFilmIndex, model.FilmIndexImportOriginIndex) {
		return nil, nil, nil
	}
	return ReplayPendingCrossImportedFilms(ctx, gdb, false)
}

// ReplayPendingCrossImportedFilms 在 idx_film_index_import_origin 就绪后，补追索引创建窗口内暂存（或全量自动追更）的来源片目。
func ReplayPendingCrossImportedFilms(ctx context.Context, gdb *gorm.DB, sweepAllAutoSync bool) (syncedMids []int64, notifyMids []int64, err error) {
	if gdb == nil {
		return nil, nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if gdb.Dialector != nil && gdb.Dialector.Name() == "mysql" &&
		!snapshot.TableIndexReady(gdb, model.TableFilmIndex, model.FilmIndexImportOriginIndex) {
		return nil, nil, nil
	}

	pending := drainPendingCrossSync()
	if sweepAllAutoSync {
		type originPair struct {
			ImportSourceId  string
			ImportSourceMid int64
		}
		filmFrom := model.TableFilmIndex
		if gdb.Dialector != nil && gdb.Dialector.Name() == "mysql" {
			filmFrom += " USE INDEX (`" + model.FilmIndexImportOriginIndex + "`)"
		}
		var pairs []originPair
		if qErr := gdb.WithContext(ctx).Table(filmFrom).
			Select("DISTINCT import_source_id, import_source_mid").
			Where("deleted_at IS NULL AND import_source_id > '' AND import_source_mid > 0 AND import_auto_sync = ?", true).
			Scan(&pairs).Error; qErr != nil {
			enqueuePendingCrossSyncMap(pending)
			return nil, nil, qErr
		}
		if len(pairs) > 0 {
			merged := make(map[string]map[int64]struct{}, len(pending))
			for srcID, mids := range pending {
				set := make(map[int64]struct{}, len(mids))
				for _, mid := range mids {
					set[mid] = struct{}{}
				}
				merged[srcID] = set
			}
			for _, p := range pairs {
				srcID := strings.TrimSpace(p.ImportSourceId)
				if srcID == "" || p.ImportSourceMid <= 0 {
					continue
				}
				set := merged[srcID]
				if set == nil {
					set = make(map[int64]struct{})
					merged[srcID] = set
				}
				set[p.ImportSourceMid] = struct{}{}
			}
			pending = make(map[string][]int64, len(merged))
			for srcID, set := range merged {
				mids := make([]int64, 0, len(set))
				for mid := range set {
					mids = append(mids, mid)
				}
				sort.Slice(mids, func(i, j int) bool { return mids[i] < mids[j] })
				pending[srcID] = mids
			}
		}
	}
	if len(pending) == 0 {
		return nil, nil, nil
	}

	sources := sourcecatalog.GetCollectSourceListTx(gdb)
	sourcesByID := make(map[string]*model.FilmSource, len(sources))
	for i := range sources {
		id := strings.TrimSpace(sources[i].Id)
		if id != "" {
			sourcesByID[id] = &sources[i]
		}
	}

	originIDs := make([]string, 0, len(pending))
	for srcID := range pending {
		originIDs = append(originIDs, srcID)
	}
	sort.Strings(originIDs)

	for idx, originID := range originIDs {
		originSrc := sourcesByID[originID]
		if originSrc == nil || !originSrc.State || sourcecatalog.IsSourceDeleting(originID) {
			continue
		}
		originMids := pending[originID]
		var sMids, nMids []int64
		txErr := runCrossSyncTx(ctx, gdb, func(tx *gorm.DB) error {
			var syncErr error
			sMids, nMids, syncErr = syncCrossImportedFilmsTx(tx, originSrc, originMids, sources)
			return syncErr
		})
		if txErr != nil {
			remaining := make(map[string][]int64, len(originIDs)-idx)
			for _, remID := range originIDs[idx:] {
				remaining[remID] = pending[remID]
			}
			enqueuePendingCrossSyncMap(remaining)
			return uniqueMIDs(syncedMids), uniqueMIDs(notifyMids), txErr
		}
		syncedMids = append(syncedMids, sMids...)
		notifyMids = append(notifyMids, nMids...)
	}
	return uniqueMIDs(syncedMids), uniqueMIDs(notifyMids), nil
}
