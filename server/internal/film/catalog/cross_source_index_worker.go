package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"

	"server/internal/config"
	"server/internal/film/shared"
	"server/internal/infra/db"
	"server/internal/infra/syslog"
	"server/internal/model"
)

const (
	defaultFTSBackfillBatchSize = 1000
	defaultFTSBatchPause        = 200 * time.Millisecond
	collectingFTSYieldPause     = 500 * time.Millisecond
	ddlMaxAttempts              = 3
)

var (
	// FTSBackfillBatchSize 每次回填批大小（测试可覆盖）。
	FTSBackfillBatchSize = defaultFTSBackfillBatchSize
	// FTSBackfillBatchPause 批间让路休眠（测试可覆盖）。
	FTSBackfillBatchPause = defaultFTSBatchPause
	ddlRetryWait          = 5 * time.Second
)

// OnOriginIndexReady 在 idx_film_index_import_origin 就绪后触发，由 bootstrap.Wire() 注入，用于补追暂存的跨站导入更新。
var OnOriginIndexReady func(ctx context.Context, gdb *gorm.DB, createdNow bool)

// StartCrossSourceBackgroundTasks 在 HTTP 就绪并完成健康检查窗口建表后，串行异步执行：
// 1. 在线无锁 B-Tree 索引创建（idx_playlist_source_kind_mid、idx_film_index_import_origin）与旧索引清理；
// 2. 索引阶段结束后再低优先级回填 film_name_fts，避免 DDL 与全量回填并发抢占 film_index 锁与磁盘 I/O。
func StartCrossSourceBackgroundTasks(ctx context.Context, isCollecting func() bool) {
	if db.Mdb == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[CrossSource] 后台索引与回填任务异常恢复: %v", r)
			}
		}()
		EnsureCrossSourceAsyncIndexes(ctx, db.Mdb)
		if _, err := BackfillFilmNameFTS(ctx, db.Mdb, isCollecting); err != nil && ctx.Err() == nil {
			syslog.Warnf("[CrossSource] film_name_fts 存量回填失败: %v", err)
		}
	}()
}

func waitWithContext(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx == nil || ctx.Err() == nil
	}
	if ctx == nil {
		time.Sleep(d)
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func isRetryableMySQLDDLError(err error) bool {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		return mysqlErr.Number == 1205 || mysqlErr.Number == 1213
	}
	return false
}

func execDDLWithRetry(ctx context.Context, execFn func() error) error {
	var err error
	for attempt := 1; attempt <= ddlMaxAttempts; attempt++ {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		err = execFn()
		if err == nil || !isRetryableMySQLDDLError(err) || attempt == ddlMaxAttempts {
			return err
		}
		syslog.Warnf("[CrossSource] 在线 DDL 获取元数据锁超时/冲突，%s 后重试 (%d/%d): %v", ddlRetryWait, attempt, ddlMaxAttempts, err)
		if !waitWithContext(ctx, ddlRetryWait) {
			return ctx.Err()
		}
	}
	return err
}

func acquireMySQLAdvisoryLock(ctx context.Context, conn *sql.DB, lockName string) (*sql.Conn, func(), bool, error) {
	if conn == nil {
		return nil, func() {}, true, nil
	}
	sqlConn, err := conn.Conn(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	var locked int
	if err := sqlConn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 0)", lockName).Scan(&locked); err != nil {
		_ = sqlConn.Close()
		return nil, nil, false, err
	}
	if locked != 1 {
		_ = sqlConn.Close()
		return nil, nil, false, nil
	}
	return sqlConn, func() {
		relCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = sqlConn.ExecContext(relCtx, "SELECT RELEASE_LOCK(?)", lockName)
		_ = sqlConn.Close()
	}, true, nil
}

func mysqlIndexExists(gdb *gorm.DB, tableName, indexName string) (bool, error) {
	var n int64
	err := gdb.Raw(`
		SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ?
	`, tableName, indexName).Scan(&n).Error
	return n > 0, err
}

func mysqlIndexFirstCol(gdb *gorm.DB, tableName, indexName string) (string, error) {
	var colName string
	err := gdb.Raw(`
		SELECT column_name FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ? AND seq_in_index = 1
		LIMIT 1
	`, tableName, indexName).Scan(&colName).Error
	return colName, err
}

// EnsureCrossSourceAsyncIndexes 串行以 ALGORITHM=INPLACE, LOCK=NONE 创建跨站检索与导入索引，完成后下线旧索引。
func EnsureCrossSourceAsyncIndexes(ctx context.Context, gdb *gorm.DB) {
	if gdb == nil || gdb.Dialector == nil || gdb.Dialector.Name() != "mysql" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ddlDB := gdb
	var lockedConn *sql.Conn
	if gdb == db.Mdb && strings.TrimSpace(config.MysqlDsn) != "" {
		c, err := db.OpenLongReadConn(config.MysqlDsn)
		if err != nil {
			syslog.Warnf("[CrossSource] 打开异步建索引长连接失败: %v", err)
			return
		}
		defer c.Close()
		var release func()
		var ok bool
		var lockErr error
		lockedConn, release, ok, lockErr = acquireMySQLAdvisoryLock(ctx, c, "ecohub_async_index_ddl")
		if lockErr != nil || !ok {
			return
		}
		defer release()
		// 限制 MDL 等待上限为 10 秒，避免 Waiting for table metadata lock 拖垮业务读请求。
		if _, err := lockedConn.ExecContext(ctx, "SET SESSION net_read_timeout = 1800, net_write_timeout = 1800, lock_wait_timeout = 10"); err != nil {
			syslog.Warnf("[CrossSource] 设置异步建索引超时失败: %v", err)
			return
		}
	}

	execDDL := func(query string) error {
		return execDDLWithRetry(ctx, func() error {
			if lockedConn != nil {
				_, err := lockedConn.ExecContext(ctx, query)
				return err
			}
			return ddlDB.WithContext(ctx).Exec(query).Error
		})
	}

	ensureInplaceIndex := func(tableName, indexName, cols string) (ready bool, createdNow bool) {
		exists, err := mysqlIndexExists(ddlDB, tableName, indexName)
		if err != nil || exists {
			return exists, false
		}
		log.Printf("[CrossSource] 后台在线建索引 %s.%s (%s)...", tableName, indexName, cols)
		ddl := fmt.Sprintf("ALTER TABLE %s ADD INDEX %s (%s), ALGORITHM=INPLACE, LOCK=NONE", tableName, indexName, cols)
		err = execDDL(ddl)
		var mysqlErr *mysql.MySQLError
		if err == nil || (errors.As(err, &mysqlErr) && mysqlErr.Number == 1061) {
			log.Printf("[CrossSource] 在线索引已就绪 %s.%s", tableName, indexName)
			return true, err == nil
		}
		syslog.Warnf("[CrossSource] 在线建索引失败 %s.%s: %v", tableName, indexName, err)
		return false, false
	}

	// 1. 新覆盖索引就绪后，再在线清理旧双列索引 idx_playlist_source_mid
	if playlistReady, _ := ensureInplaceIndex(model.TableFilmSourcePlaylist, model.PlaylistSourceKindMidIndex, "source_id, line_kind, mid"); playlistReady {
		if legacyExists, err := mysqlIndexExists(ddlDB, model.TableFilmSourcePlaylist, model.PlaylistSourceMidLegacyIndex); err == nil && legacyExists {
			dropSQL := fmt.Sprintf(
				"ALTER TABLE %s DROP INDEX %s, ALGORITHM=INPLACE, LOCK=NONE",
				model.TableFilmSourcePlaylist, model.PlaylistSourceMidLegacyIndex,
			)
			if err := execDDL(dropSQL); err != nil {
				var mysqlErr *mysql.MySQLError
				if !errors.As(err, &mysqlErr) || mysqlErr.Number != 1091 {
					syslog.Warnf("[CrossSource] 清理旧索引 %s 失败: %v", model.PlaylistSourceMidLegacyIndex, err)
				}
			} else {
				log.Printf("[CrossSource] 已下线旧索引 %s.%s", model.TableFilmSourcePlaylist, model.PlaylistSourceMidLegacyIndex)
			}
		}
	}

	// 2. 创建跨站导入溯源与追更复合索引 (import_source_id, import_source_mid, first_source_id)
	// 若历史版本曾创建过 first_source_id 在前的旧序索引，则先在线重建为新列序以兼顾原站采集反向联动。
	if firstCol, colErr := mysqlIndexFirstCol(ddlDB, model.TableFilmIndex, model.FilmIndexImportOriginIndex); colErr == nil &&
		firstCol != "" && firstCol != "import_source_id" {
		dropSQL := fmt.Sprintf(
			"ALTER TABLE %s DROP INDEX %s, ALGORITHM=INPLACE, LOCK=NONE",
			model.TableFilmIndex, model.FilmIndexImportOriginIndex,
		)
		if err := execDDL(dropSQL); err != nil {
			syslog.Warnf("[CrossSource] 重建前清理旧序索引 %s 失败: %v", model.FilmIndexImportOriginIndex, err)
		}
	}
	if originReady, createdNow := ensureInplaceIndex(model.TableFilmIndex, model.FilmIndexImportOriginIndex, "import_source_id, import_source_mid, first_source_id"); originReady && OnOriginIndexReady != nil {
		replayDB := ddlDB
		if gdb == db.Mdb {
			var closeReplay func()
			replayDB, closeReplay = db.OpenLongSession(ddlDB)
			defer closeReplay()
		}
		OnOriginIndexReady(ctx, replayDB, createdNow)
	}
}

// BackfillFilmNameFTS 按 mid 游标分批回填 film_name_fts（忽略软删除，支持断点续传与采集让路）。
func BackfillFilmNameFTS(ctx context.Context, gdb *gorm.DB, isCollecting func() bool) (int64, error) {
	if gdb == nil || !shared.HasFilmNameFTSTable(gdb) {
		return 0, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if gdb.Dialector != nil && gdb.Dialector.Name() == "mysql" {
		sqlDB, err := gdb.DB()
		if err != nil {
			return 0, err
		}
		_, release, ok, lockErr := acquireMySQLAdvisoryLock(ctx, sqlDB, "ecohub_fts_backfill")
		if lockErr != nil {
			return 0, lockErr
		}
		if !ok {
			return 0, nil
		}
		defer release()
	}

	var state model.FilmNameFTSState
	lastMid := int64(0)
	if err := gdb.WithContext(ctx).Where("id = ?", 1).Take(&state).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, err
		}
	} else {
		if state.Ready {
			return 0, nil
		}
		lastMid = state.LastMid
	}

	batchSize := FTSBackfillBatchSize
	if batchSize <= 0 {
		batchSize = defaultFTSBackfillBatchSize
	}
	pause := FTSBackfillBatchPause
	if pause <= 0 {
		pause = defaultFTSBatchPause
	}

	type filmNameRow struct {
		Mid  int64
		Name string
	}

	var totalBackfilled int64
	for {
		if ctx.Err() != nil {
			return totalBackfilled, ctx.Err()
		}
		for isCollecting != nil && isCollecting() {
			if !waitWithContext(ctx, collectingFTSYieldPause) {
				return totalBackfilled, ctx.Err()
			}
		}

		var rows []filmNameRow
		if err := gdb.WithContext(ctx).
			Table(model.TableFilmIndex).
			Select("mid, name").
			Where("deleted_at IS NULL AND mid > ?", lastMid).
			Order("mid ASC").
			Limit(batchSize).
			Find(&rows).Error; err != nil {
			return totalBackfilled, err
		}
		if len(rows) == 0 {
			if err := shared.SaveFilmNameFTSBackfillState(gdb.WithContext(ctx), lastMid, true); err != nil {
				return totalBackfilled, err
			}
			if totalBackfilled > 0 {
				log.Printf("[CrossSource] film_name_fts 存量回填完成，共处理 %d 条 (last_mid=%d)", totalBackfilled, lastMid)
			}
			return totalBackfilled, nil
		}

		ftsRows := make([]model.FilmNameFTS, 0, len(rows))
		for _, r := range rows {
			ftsRows = append(ftsRows, model.FilmNameFTS{
				Mid:  r.Mid,
				Name: r.Name,
			})
		}
		if err := shared.UpsertFilmNameFTSTx(gdb.WithContext(ctx), ftsRows); err != nil {
			return totalBackfilled, err
		}

		lastMid = rows[len(rows)-1].Mid
		totalBackfilled += int64(len(rows))
		if err := shared.SaveFilmNameFTSBackfillState(gdb.WithContext(ctx), lastMid, false); err != nil {
			return totalBackfilled, err
		}

		if len(rows) < batchSize {
			if err := shared.SaveFilmNameFTSBackfillState(gdb.WithContext(ctx), lastMid, true); err != nil {
				return totalBackfilled, err
			}
			if totalBackfilled > 0 {
				log.Printf("[CrossSource] film_name_fts 存量回填完成，共处理 %d 条 (last_mid=%d)", totalBackfilled, lastMid)
			}
			return totalBackfilled, nil
		}

		if !waitWithContext(ctx, pause) {
			return totalBackfilled, ctx.Err()
		}
	}
}
