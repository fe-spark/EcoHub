package catalog

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	mysqldriver "github.com/go-sql-driver/mysql"
	"server/internal/film/shared"
	"server/internal/infra/db"
	"server/internal/model"

	"gorm.io/gorm"
)

var (
	// 单轮从 film_index 捞取待删 mid 的窗口上限，随后在内存中按主键升序切批，避免 SQL filesort。
	sourceCleanPluckWindow = 2000
	// 单事务级联删除归属影片档案的初始批大小（由 1000 降为 200，控制二级索引写放大与锁持有时间）。
	sourceCleanOwnedBatch = 200
	// 发生超时或瞬时断连时，归属影片单批降级重试的最小批大小。
	sourceCleanOwnedMinBatch = 25
	// DeleteBySourceBatched 的初始批大小（由 3000 降为 500，降低含 longtext 表删除单批耗时）。
	sourceCleanRowBatch = 500
	// DeleteBySourceBatched 降批重试的最小批大小。
	sourceCleanRowMinBatch = 50
	// 进度回调上报步长（每累计清理满该数量向前端推送一次已删计数）。
	sourceCleanProgressStep = 1000
	// 仅供单元测试注入瞬时超时/异常的钩子，生产环境恒为 nil。
	cleanBeforeOwnedChunkHook func(mids []int64) error
)

type longCleanSession struct {
	db      *gorm.DB
	cleanup func()
}

func newLongCleanSession() *longCleanSession {
	conn, cleanup := db.OpenLongSession(db.Mdb)
	return &longCleanSession{db: conn, cleanup: cleanup}
}

func (s *longCleanSession) reopen() {
	if s.cleanup != nil {
		s.cleanup()
	}
	s.db, s.cleanup = db.OpenLongSession(db.Mdb)
}

func (s *longCleanSession) close() {
	if s.cleanup != nil {
		s.cleanup()
		s.cleanup = nil
	}
}

type adaptiveBatchControl struct {
	defaultSize int
	minSize     int
	size        int
	cleanStreak int
	minRetried  bool
}

func newAdaptiveBatchControl(initial, minVal, defInitial, defMin int) *adaptiveBatchControl {
	defSize := initial
	if defSize <= 0 {
		defSize = defInitial
	}
	minSize := minVal
	if minSize <= 0 {
		minSize = defMin
	}
	if minSize > defSize {
		minSize = defSize
	}
	return &adaptiveBatchControl{defaultSize: defSize, minSize: minSize, size: defSize}
}

func (c *adaptiveBatchControl) handleRetryableErr(attempted int, err error, reopen func(), onShrink func(oldSize, newSize int)) bool {
	c.cleanStreak = 0
	if !isRetryableCleanErr(err) {
		return false
	}
	base := attempted
	if base <= 0 || c.size < base {
		base = c.size
	}
	if base > c.minSize {
		next := max(base/2, c.minSize)
		onShrink(attempted, next)
		c.size = next
		c.minRetried = false
		reopen()
		return true
	}
	if !c.minRetried {
		c.minRetried = true
		reopen()
		return true
	}
	return false
}

func (c *adaptiveBatchControl) recordSuccess() {
	c.minRetried = false
	c.cleanStreak++
	if c.size < c.defaultSize && c.cleanStreak >= 4 {
		c.size = min(c.size*2, c.defaultSize)
		c.cleanStreak = 0
	}
}

func isRetryableCleanErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, driver.ErrBadConn) {
		return true
	}
	var mysqlErr *mysqldriver.MySQLError
	if errors.As(err, &mysqlErr) {
		switch mysqlErr.Number {
		case 1205, 1213, 1317, 2006, 2013:
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range []string{"i/o timeout", "timeout", "deadline exceeded", "invalid connection", "bad connection", "broken pipe", "connection reset", "unexpected eof"} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

// CascadeCleanSourceData 分短事务批量删除该站档案与挂载数据，避免大站长事务锁库。
func CascadeCleanSourceData(id string) ([]int64, error) {
	if db.Mdb == nil {
		return nil, errors.New("数据库未连接")
	}
	return CleanSourceDataBatched(id)
}

// deleteHomeRecommendsBySource 清理指定采集站的首页推荐分组与条目，并复位该站初始化标记。
func deleteHomeRecommendsBySource(conn *gorm.DB, sourceID string) error {
	if conn.Migrator().HasTable(&model.HomeRecommendItem{}) {
		if err := conn.Where("source_id = ?", sourceID).Delete(&model.HomeRecommendItem{}).Error; err != nil {
			return err
		}
	}
	if conn.Migrator().HasTable(&model.HomeRecommendGroup{}) {
		if err := conn.Where("source_id = ?", sourceID).Delete(&model.HomeRecommendGroup{}).Error; err != nil {
			return err
		}
	}
	if conn.Migrator().HasTable(&model.FilmSource{}) && conn.Migrator().HasColumn(&model.FilmSource{}, "home_recommend_inited") {
		if err := conn.Model(&model.FilmSource{}).
			Where("id = ?", sourceID).
			Update("home_recommend_inited", false).Error; err != nil {
			return err
		}
	}
	return nil
}

func CleanSourceDataBatched(id string) ([]int64, error) {
	return CleanSourceDataBatchedWithProgress(id, nil)
}

// CleanSourceDataBatchedWithProgress 使用独立长读超时会话分小批清理指定采集站的归属档案与挂载表，
// 支持主键内存排序、超时自动降批重试及实时已清理进度回调。
func CleanSourceDataBatchedWithProgress(id string, onProgress func(deletedFilms int)) ([]int64, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("采集站不存在")
	}
	if db.Mdb == nil {
		return nil, errors.New("数据库未连接")
	}
	_ = EnsureFilmSourceDeletedIndex()
	pluckWindow := sourceCleanPluckWindow
	if pluckWindow <= 0 {
		pluckWindow = 2000
	}

	session := newLongCleanSession()
	defer session.close()

	var allOwned []int64
	lastReported := 0
	flushProgress := func() {
		if onProgress != nil && len(allOwned) > lastReported {
			lastReported = len(allOwned)
			onProgress(lastReported)
		}
	}
	for {
		var chunkMids []int64
		if err := session.db.Unscoped().Model(&model.FilmIndex{}).Where("first_source_id = ?", id).Limit(pluckWindow).Pluck("mid", &chunkMids).Error; err != nil {
			if isRetryableCleanErr(err) {
				session.reopen()
				err = session.db.Unscoped().Model(&model.FilmIndex{}).Where("first_source_id = ?", id).Limit(pluckWindow).Pluck("mid", &chunkMids).Error
			}
			if err != nil {
				return allOwned, wrapPartialCleanErr(len(allOwned), err)
			}
		}
		if len(chunkMids) == 0 {
			break
		}
		// 内存按主键 mid 升序排列后切批，兼顾无 SQL filesort 与聚集索引页局部顺序访问。
		slices.Sort(chunkMids)
		committed, err := deleteOwnedFilmsBatched(session, id, chunkMids, len(allOwned), &lastReported, onProgress)
		allOwned = append(allOwned, committed...)
		if err != nil {
			flushProgress()
			return allOwned, wrapPartialCleanErr(len(allOwned), err)
		}
	}
	flushProgress()
	if err := clearCrossImportBindingsBySource(session, id); err != nil {
		return allOwned, wrapPartialCleanErr(len(allOwned), err)
	}
	if err := deleteBySourceWithSession(session, &model.FilmSourcePlaylist{}, model.TableFilmSourcePlaylist, "source_id", id); err != nil {
		return allOwned, wrapPartialCleanErr(len(allOwned), err)
	}
	if err := deleteBySourceWithSession(session, &model.MovieSourceMapping{}, model.TableMovieSourceMapping, "source_id", id); err != nil {
		return allOwned, wrapPartialCleanErr(len(allOwned), err)
	}
	if err := session.db.Where("source_id = ?", id).Delete(&model.BannerSlot{}).Error; err != nil {
		return allOwned, wrapPartialCleanErr(len(allOwned), err)
	}
	if session.db.Migrator().HasTable(&model.BannerQuickConfig{}) {
		if err := session.db.Where("source_id = ?", id).Delete(&model.BannerQuickConfig{}).Error; err != nil {
			return allOwned, wrapPartialCleanErr(len(allOwned), err)
		}
	}
	if err := deleteHomeRecommendsBySource(session.db, id); err != nil {
		return allOwned, wrapPartialCleanErr(len(allOwned), err)
	}
	return allOwned, nil
}

func wrapPartialCleanErr(cleaned int, err error) error {
	if err == nil || cleaned <= 0 {
		return err
	}
	return fmt.Errorf("已清理 %d 部归属影片（可直接重试继续清理剩余数据）: %w", cleaned, err)
}

// AssertSourceDataCleanedTx 删站前断言该站核心数据已全部清理完毕。
// 若仍有残留（如归属档案、播放列表、源站映射、采集清单等），阻断删除站点配置，防止出现不可回收的孤儿垃圾数据。
func AssertSourceDataCleanedTx(tx *gorm.DB, sourceID string) error {
	sourceID = strings.TrimSpace(sourceID)
	if tx == nil || sourceID == "" {
		return nil
	}
	var count int64
	if err := tx.Unscoped().Model(&model.FilmIndex{}).Where("first_source_id = ?", sourceID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("采集站影片档案未清理完毕（剩余 %d 部），保留站点以供重试", count)
	}
	if err := tx.Model(&model.FilmSourcePlaylist{}).Where("source_id = ?", sourceID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("采集站播放列表未清理完毕（剩余 %d 条），保留站点以供重试", count)
	}
	if err := tx.Model(&model.MovieSourceMapping{}).Where("source_id = ?", sourceID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("采集站影片映射未清理完毕（剩余 %d 条），保留站点以供重试", count)
	}
	if tx.Migrator().HasColumn(&model.FilmIndex{}, "import_source_id") {
		isMySQL := tx.Dialector != nil && tx.Dialector.Name() == "mysql"
		if !isMySQL || hasImportOriginPrefixIndex(tx) {
			tableRef := model.TableFilmIndex
			if isMySQL {
				tableRef += " USE INDEX (`" + model.FilmIndexImportOriginIndex + "`)"
			}
			if err := tx.Table(tableRef).Where("import_source_id = ?", sourceID).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return fmt.Errorf("跨站导入追随数据未清理完毕（剩余 %d 条），保留站点以供重试", count)
			}
		} else {
			log.Printf("[Spider] 索引 %s 尚未以 import_source_id 就绪，跳过删站终态事务 COUNT(*) 防全表阻塞 source_id=%s", model.FilmIndexImportOriginIndex, sourceID)
		}
	}
	return nil
}

func DeleteBySourceBatched(modelPtr any, tableName, col, sourceID string) error {
	if db.Mdb == nil || strings.TrimSpace(sourceID) == "" {
		return nil
	}
	session := newLongCleanSession()
	defer session.close()
	return deleteBySourceWithSession(session, modelPtr, tableName, col, sourceID)
}

func hasImportOriginPrefixIndex(conn *gorm.DB) bool {
	if conn == nil || conn.Dialector == nil || conn.Dialector.Name() != "mysql" {
		return false
	}
	col, err := mysqlIndexFirstCol(conn, model.TableFilmIndex, model.FilmIndexImportOriginIndex)
	return err == nil && col == "import_source_id"
}

var clearCrossImportFieldMap = map[string]any{
	"import_source_id":  "",
	"import_source_mid": 0,
	"import_auto_sync":  false,
	"import_sync_lines": "",
}

func clearCrossImportBindingsBySource(session *longCleanSession, sourceID string) error {
	sourceID = strings.TrimSpace(sourceID)
	if session == nil || session.db == nil || sourceID == "" {
		return nil
	}
	if !session.db.Migrator().HasTable(&model.FilmIndex{}) ||
		!session.db.Migrator().HasColumn(&model.FilmIndex{}, "import_source_id") {
		return nil
	}
	if session.db.Dialector == nil || session.db.Dialector.Name() != "mysql" {
		return session.db.Unscoped().Model(&model.FilmIndex{}).
			Where("import_source_id = ?", sourceID).
			Updates(clearCrossImportFieldMap).Error
	}
	if !hasImportOriginPrefixIndex(session.db) {
		return clearCrossImportBindingsByPrimaryCursor(session, sourceID)
	}
	batchCtrl := newAdaptiveBatchControl(sourceCleanRowBatch, sourceCleanRowMinBatch, 500, 50)
	query := "UPDATE " + model.TableFilmIndex +
		" USE INDEX (`" + model.FilmIndexImportOriginIndex + "`)" +
		" SET import_source_id = '', import_source_mid = 0, import_auto_sync = 0, import_sync_lines = ''" +
		" WHERE import_source_id = ? LIMIT ?"
	totalCleared := int64(0)
	for {
		res := session.db.Exec(query, sourceID, batchCtrl.size)
		err := res.Error
		rowsAffected := res.RowsAffected
		if err != nil {
			if batchCtrl.handleRetryableErr(batchCtrl.size, err, session.reopen, func(oldSize, newSize int) {
				log.Printf("[Spider] 分批解绑跨站追随数据触发降批重试: 原批次=%d 新批次=%d (source_id=%s, err=%v)", oldSize, newSize, sourceID, err)
			}) {
				continue
			}
			return err
		}
		totalCleared += rowsAffected
		if rowsAffected < int64(batchCtrl.size) {
			break
		}
		batchCtrl.recordSuccess()
	}
	if totalCleared > 0 {
		log.Printf("[Spider] 分批解绑跨站追随数据完成 source_id=%s 共清理 %d 条", sourceID, totalCleared)
	}
	return nil
}

// clearCrossImportBindingsByPrimaryCursor 当 idx_film_index_import_origin 尚未就绪时，按主键只读分窗筛选并用 mid 点更新，避免全表加锁阻塞写入。
func clearCrossImportBindingsByPrimaryCursor(session *longCleanSession, sourceID string) error {
	scanCtrl := newAdaptiveBatchControl(sourceCleanPluckWindow, 200, 2000, 200)
	var cursor int64
	totalCleared := int64(0)
	for {
		var rows []struct {
			Mid            int64
			ImportSourceId string
		}
		err := session.db.Unscoped().Model(&model.FilmIndex{}).
			Select("mid, import_source_id").
			Where("mid > ?", cursor).
			Order("mid ASC").
			Limit(scanCtrl.size).
			Find(&rows).Error
		if err != nil {
			if scanCtrl.handleRetryableErr(scanCtrl.size, err, session.reopen, func(oldSize, newSize int) {
				log.Printf("[Spider] 游标扫描跨站追随数据降窗重试: 原窗口=%d 新窗口=%d (source_id=%s, err=%v)", oldSize, newSize, sourceID, err)
			}) {
				continue
			}
			return err
		}
		if len(rows) == 0 {
			break
		}
		cursor = rows[len(rows)-1].Mid
		scanCtrl.recordSuccess()

		matched := make([]int64, 0)
		for _, r := range rows {
			if strings.TrimSpace(r.ImportSourceId) == sourceID {
				matched = append(matched, r.Mid)
			}
		}
		for i := 0; i < len(matched); i += 200 {
			chunk := matched[i:min(i+200, len(matched))]
			if upErr := session.db.Unscoped().Model(&model.FilmIndex{}).
				Where("mid IN ? AND import_source_id = ?", chunk, sourceID).
				Updates(clearCrossImportFieldMap).Error; upErr != nil {
				return upErr
			}
			totalCleared += int64(len(chunk))
		}
		if len(rows) < scanCtrl.size {
			break
		}
	}
	if totalCleared > 0 {
		log.Printf("[Spider] 主键游标解绑跨站追随数据完成 source_id=%s 共清理 %d 条", sourceID, totalCleared)
	}
	return nil
}

func deleteBySourceWithSession(session *longCleanSession, modelPtr any, tableName, col, sourceID string) error {
	sourceID = strings.TrimSpace(sourceID)
	if session == nil || session.db == nil || sourceID == "" {
		return nil
	}
	if !session.db.Migrator().HasTable(tableName) {
		return nil
	}
	if session.db.Dialector == nil || session.db.Dialector.Name() != "mysql" {
		return session.db.Where(col+" = ?", sourceID).Delete(modelPtr).Error
	}
	batchCtrl := newAdaptiveBatchControl(sourceCleanRowBatch, sourceCleanRowMinBatch, 500, 50)
	query := "DELETE FROM " + tableName + " WHERE " + col + " = ? LIMIT ?"
	totalDeleted := int64(0)
	for {
		res := session.db.Exec(query, sourceID, batchCtrl.size)
		err := res.Error
		rowsAffected := res.RowsAffected
		if err != nil {
			if batchCtrl.handleRetryableErr(batchCtrl.size, err, session.reopen, func(oldSize, newSize int) {
				log.Printf("[Spider] 分批清理 %s 触发降批重试: 原批次=%d 新批次=%d (source_id=%s, err=%v)", tableName, oldSize, newSize, sourceID, err)
			}) {
				continue
			}
			return err
		}
		totalDeleted += rowsAffected
		if rowsAffected < int64(batchCtrl.size) {
			break
		}
		batchCtrl.recordSuccess()
		if totalDeleted%10000 < int64(batchCtrl.size) {
			log.Printf("[Spider] 分批清理 %s 进行中: 已清理 %d 行 (source_id=%s)", tableName, totalDeleted, sourceID)
		}
	}
	if totalDeleted > 0 {
		log.Printf("[Spider] 分批清理 %s 完成 source_id=%s 共清理 %d 行", tableName, sourceID, totalDeleted)
	}
	return nil
}

// DeleteFilmCascadeTx 在事务内按 mid 分批级联删除影片关联数据（播放源、匹配键、映射、轮播、刮削记录与索引）。
func DeleteFilmCascadeTx(tx *gorm.DB, mids []int64) error {
	for i := 0; i < len(mids); i += 200 {
		if err := deleteOwnedFilmChunk(tx, mids[i:min(i+200, len(mids))]); err != nil {
			return err
		}
	}
	return nil
}

func deleteOwnedFilmsBatched(session *longCleanSession, sourceID string, mids []int64, baseOwned int, lastReported *int, onProgress func(deletedFilms int)) ([]int64, error) {
	total := len(mids)
	if total == 0 {
		return nil, nil
	}
	batchCtrl := newAdaptiveBatchControl(sourceCleanOwnedBatch, sourceCleanOwnedMinBatch, 200, 25)
	progressStep := sourceCleanProgressStep
	if progressStep <= 0 {
		progressStep = 1000
	}
	committed := make([]int64, 0, total)
	if baseOwned == 0 {
		log.Printf("[Spider] 开始分批删除归属站点影片档案 source_id=%s 首批待删=%d 初始批大小=%d", sourceID, total, batchCtrl.size)
	}
	offset := 0
	for offset < total {
		end := min(offset+batchCtrl.size, total)
		chunk := mids[offset:end]
		var err error
		if cleanBeforeOwnedChunkHook != nil {
			err = cleanBeforeOwnedChunkHook(chunk)
		}
		if err == nil {
			err = session.db.Transaction(func(tx *gorm.DB) error {
				return deleteOwnedFilmChunk(tx, chunk)
			})
		}
		if err != nil {
			if batchCtrl.handleRetryableErr(len(chunk), err, session.reopen, func(oldSize, newSize int) {
				log.Printf("[Spider] 删站影片档案触发降批重试 source_id=%s 原批次=%d 新批次=%d 已清理=%d err=%v",
					sourceID, oldSize, newSize, baseOwned+len(committed), err)
			}) {
				continue
			}
			return committed, err
		}
		committed = append(committed, chunk...)
		offset = end
		batchCtrl.recordSuccess()

		totalCleaned := baseOwned + len(committed)
		if onProgress != nil && totalCleaned-*lastReported >= progressStep {
			*lastReported = totalCleaned
			onProgress(totalCleaned)
		}
		if totalCleaned%10000 < len(chunk) || offset == total {
			log.Printf("[Spider] 分批清理影片档案进度: 累计=%d 本轮=%d/%d (source_id=%s)", totalCleaned, offset, total, sourceID)
		}
	}
	return committed, nil
}

func deleteOwnedFilmChunk(tx *gorm.DB, mids []int64) error {
	if len(mids) == 0 {
		return nil
	}
	if err := tx.Where("mid IN ?", mids).Delete(&model.FilmSourcePlaylist{}).Error; err != nil {
		return err
	}
	if err := tx.Where("mid IN ?", mids).Delete(&model.MovieMatchKey{}).Error; err != nil {
		return err
	}
	if err := tx.Where("global_mid IN ?", mids).Delete(&model.MovieSourceMapping{}).Error; err != nil {
		return err
	}
	if err := tx.Where("mid IN ?", mids).Delete(&model.BannerSlot{}).Error; err != nil {
		return err
	}
	if tx.Migrator().HasTable(&model.HomeRecommendItem{}) {
		if err := tx.Where("mid IN ?", mids).Delete(&model.HomeRecommendItem{}).Error; err != nil {
			return err
		}
	}
	if err := tx.Where("mid IN ?", mids).Delete(&model.FilmTMDBScrape{}).Error; err != nil {
		return err
	}
	if err := shared.DeleteFilmNameFTSTx(tx, mids); err != nil {
		return err
	}
	return tx.Unscoped().Where("mid IN ?", mids).Delete(&model.FilmIndex{}).Error
}
