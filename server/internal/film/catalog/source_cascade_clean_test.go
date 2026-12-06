package catalog

import (
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/testutil"
)

func setupCascadeCleanUnitDB(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	origMdb := db.Mdb
	db.Mdb = gdb
	t.Cleanup(func() { db.Mdb = origMdb })

	if err := gdb.AutoMigrate(
		&model.FilmSource{},
		&model.FilmIndex{},
		&model.FilmSourcePlaylist{},
		&model.MovieMatchKey{},
		&model.MovieSourceMapping{},
		&model.BannerSlot{},
		&model.BannerQuickConfig{},
		&model.HomeRecommendGroup{},
		&model.HomeRecommendItem{},
		&model.FilmTMDBScrape{},
	); err != nil {
		t.Fatal(err)
	}
	return gdb
}

func seedOwnedFilms(t *testing.T, gdb *gorm.DB, sourceID string, mids []int64) {
	t.Helper()
	for _, mid := range mids {
		if err := gdb.Create(&model.FilmIndex{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: mid, FirstSourceId: sourceID},
			FilmIndexContent:  model.FilmIndexContent{Name: "测试影片"},
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.FilmSourcePlaylist{
			Mid:      mid,
			SourceId: sourceID,
			LineKind: model.LineKindPlay,
			Content:  "[]",
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.MovieMatchKey{
			Mid:      mid,
			MatchKey: "key_" + sourceID + "_" + string(rune('a'+mid%26)),
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.MovieSourceMapping{
			SourceId:  sourceID,
			SourceMid: mid * 10,
			GlobalMid: mid,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func restoreCleanTunables(t *testing.T) {
	t.Helper()
	origWindow := sourceCleanPluckWindow
	origOwned := sourceCleanOwnedBatch
	origOwnedMin := sourceCleanOwnedMinBatch
	origStep := sourceCleanProgressStep
	origHook := cleanBeforeOwnedChunkHook
	t.Cleanup(func() {
		sourceCleanPluckWindow = origWindow
		sourceCleanOwnedBatch = origOwned
		sourceCleanOwnedMinBatch = origOwnedMin
		sourceCleanProgressStep = origStep
		cleanBeforeOwnedChunkHook = origHook
	})
}

func TestCleanSourceDataBatchedWithProgress_SortsAndReports(t *testing.T) {
	gdb := setupCascadeCleanUnitDB(t)
	restoreCleanTunables(t)

	// 逆序插入 15 条归属档案，另插 2 条其他站点对照档案
	targetMids := make([]int64, 0, 15)
	for i := 15; i >= 1; i-- {
		targetMids = append(targetMids, int64(500+i))
	}
	seedOwnedFilms(t, gdb, "src_target", targetMids)
	seedOwnedFilms(t, gdb, "src_keep", []int64{901, 902})

	sourceCleanPluckWindow = 7
	sourceCleanOwnedBatch = 3
	sourceCleanOwnedMinBatch = 1
	sourceCleanProgressStep = 5

	var batchSizes []int
	cleanBeforeOwnedChunkHook = func(mids []int64) error {
		batchSizes = append(batchSizes, len(mids))
		if !slices.IsSorted(mids) {
			t.Fatalf("chunk mids not sorted: %v", mids)
		}
		return nil
	}

	var progressUpdates []int
	cleaned, err := CleanSourceDataBatchedWithProgress("src_target", func(n int) {
		progressUpdates = append(progressUpdates, n)
	})
	if err != nil {
		t.Fatalf("CleanSourceDataBatchedWithProgress failed: %v", err)
	}
	if len(cleaned) != 15 {
		t.Fatalf("cleaned = %d, want 15", len(cleaned))
	}
	for _, sz := range batchSizes {
		if sz > 3 {
			t.Fatalf("batch size %d exceeded limit 3", sz)
		}
	}
	if len(progressUpdates) < 2 || progressUpdates[len(progressUpdates)-1] != 15 {
		t.Fatalf("unexpected progress updates: %v", progressUpdates)
	}

	var remainTarget, remainKeep int64
	gdb.Unscoped().Model(&model.FilmIndex{}).Where("first_source_id = ?", "src_target").Count(&remainTarget)
	gdb.Unscoped().Model(&model.FilmIndex{}).Where("first_source_id = ?", "src_keep").Count(&remainKeep)
	if remainTarget != 0 || remainKeep != 2 {
		t.Fatalf("remainTarget=%d remainKeep=%d, want 0 and 2", remainTarget, remainKeep)
	}
}

func TestCleanSourceDataBatchedWithProgress_AdaptiveHalvingOnTimeout(t *testing.T) {
	gdb := setupCascadeCleanUnitDB(t)
	restoreCleanTunables(t)

	mids := []int64{101, 102, 103, 104, 105, 106, 107, 108, 109, 110, 111, 112}
	seedOwnedFilms(t, gdb, "src_timeout", mids)

	sourceCleanPluckWindow = 12
	sourceCleanOwnedBatch = 8
	sourceCleanOwnedMinBatch = 2
	sourceCleanProgressStep = 100

	var attempted []int
	badConnTriggered := false
	cleanBeforeOwnedChunkHook = func(chunk []int64) error {
		attempted = append(attempted, len(chunk))
		if len(chunk) > 2 {
			return errors.New("read tcp 172.18.0.5:43210->172.18.0.2:3306: i/o timeout")
		}
		if len(chunk) == 2 && !badConnTriggered {
			badConnTriggered = true
			return driver.ErrBadConn
		}
		return nil
	}

	cleaned, err := CleanSourceDataBatchedWithProgress("src_timeout", nil)
	if err != nil {
		t.Fatalf("expected adaptive retry to succeed, got err: %v", err)
	}
	if len(cleaned) != 12 {
		t.Fatalf("cleaned = %d, want 12", len(cleaned))
	}
	// 8 -> 4 -> 2，且在最小批 2 遭遇一次 ErrBadConn 重连后成功提交
	if len(attempted) < 8 || attempted[0] != 8 || attempted[1] != 4 || attempted[2] != 2 {
		t.Fatalf("unexpected adaptive batch sequence: %v", attempted)
	}
}

func TestCleanSourceDataBatchedWithProgress_PartialProgressResumable(t *testing.T) {
	gdb := setupCascadeCleanUnitDB(t)
	restoreCleanTunables(t)

	mids := []int64{201, 202, 203, 204, 205, 206, 207, 208, 209, 210}
	seedOwnedFilms(t, gdb, "src_resume", mids)

	sourceCleanPluckWindow = 10
	sourceCleanOwnedBatch = 4
	sourceCleanOwnedMinBatch = 1
	sourceCleanProgressStep = 4

	calls := 0
	cleanBeforeOwnedChunkHook = func(chunk []int64) error {
		calls++
		if calls == 2 {
			return errors.New("disk full")
		}
		return nil
	}

	var updates []int
	partial, err := CleanSourceDataBatchedWithProgress("src_resume", func(n int) {
		updates = append(updates, n)
	})
	if err == nil || !strings.Contains(err.Error(), "已清理 4 部归属影片") {
		t.Fatalf("expected partial progress error, got %v", err)
	}
	if len(partial) != 4 {
		t.Fatalf("partial = %d, want 4", len(partial))
	}
	if len(updates) != 1 || updates[0] != 4 {
		t.Fatalf("updates = %v, want [4]", updates)
	}

	// 二次重试无错误时仅继续清理剩余 6 部
	cleanBeforeOwnedChunkHook = nil
	resumed, err := CleanSourceDataBatchedWithProgress("src_resume", nil)
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if len(resumed) != 6 {
		t.Fatalf("resumed = %d, want 6", len(resumed))
	}
}

func TestIsRetryableCleanErr(t *testing.T) {
	if !isRetryableCleanErr(driver.ErrBadConn) {
		t.Fatal("driver.ErrBadConn should be retryable")
	}
	if !isRetryableCleanErr(&mysqldriver.MySQLError{Number: 1205, Message: "Lock wait timeout exceeded"}) {
		t.Fatal("MySQL 1205 should be retryable")
	}
	if !isRetryableCleanErr(errors.New("invalid connection")) {
		t.Fatal("invalid connection should be retryable")
	}
	if isRetryableCleanErr(errors.New("syntax error")) {
		t.Fatal("syntax error should not be retryable")
	}
}

func TestAdaptiveBatchControl_ShrinkAndRecovery(t *testing.T) {
	ctrl := newAdaptiveBatchControl(200, 25, 200, 25)
	reopens := 0
	reopen := func() { reopens++ }

	// 200 -> 100 -> 50 -> 25
	if !ctrl.handleRetryableErr(200, errors.New("i/o timeout"), reopen, func(_, _ int) {}) || ctrl.size != 100 {
		t.Fatalf("want size=100 after 1st shrink, got %d", ctrl.size)
	}
	if !ctrl.handleRetryableErr(100, errors.New("i/o timeout"), reopen, func(_, _ int) {}) || ctrl.size != 50 {
		t.Fatalf("want size=50 after 2nd shrink, got %d", ctrl.size)
	}
	if !ctrl.handleRetryableErr(50, errors.New("i/o timeout"), reopen, func(_, _ int) {}) || ctrl.size != 25 {
		t.Fatalf("want size=25 after 3rd shrink, got %d", ctrl.size)
	}
	// 最小批 25 允许 1 次重连兜底，再失败则退出重试
	if !ctrl.handleRetryableErr(25, driver.ErrBadConn, reopen, func(_, _ int) {}) {
		t.Fatal("want 1 final retry at minSize")
	}
	if ctrl.handleRetryableErr(25, driver.ErrBadConn, reopen, func(_, _ int) {}) {
		t.Fatal("should stop retrying after minSize already retried once")
	}
	if reopens != 4 {
		t.Fatalf("reopens = %d, want 4", reopens)
	}

	// 连续 4 次成功后逐步翻倍恢复（25 -> 50）
	for range 3 {
		ctrl.recordSuccess()
	}
	if ctrl.size != 25 {
		t.Fatalf("should stay at 25 before 4 clean batches, got %d", ctrl.size)
	}
	ctrl.recordSuccess()
	if ctrl.size != 50 {
		t.Fatalf("want recover to 50 after 4 clean batches, got %d", ctrl.size)
	}
}

