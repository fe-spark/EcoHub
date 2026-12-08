package catalog

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync/atomic"
	"testing"
	"time"

	"server/internal/film/shared"
	"server/internal/model"

	"github.com/glebarez/sqlite"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupFTSTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:fts_worker_%d_%d?mode=memory&cache=shared", time.Now().UnixNano(), rand.Intn(100000))
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := gdb.AutoMigrate(
		&model.FilmIndex{},
		&model.FilmNameFTS{},
		&model.FilmNameFTSState{},
		&model.FilmSourcePlaylist{},
		&model.MovieMatchKey{},
		&model.MovieSourceMapping{},
		&model.BannerSlot{},
		&model.HomeRecommendItem{},
		&model.FilmTMDBScrape{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return gdb
}

func TestBackfillFilmNameFTS_BatchedResumeAndSkipDeleted(t *testing.T) {
	gdb := setupFTSTestDB(t)
	origBatch, origPause := FTSBackfillBatchSize, FTSBackfillBatchPause
	FTSBackfillBatchSize = 2
	FTSBackfillBatchPause = time.Millisecond
	t.Cleanup(func() {
		FTSBackfillBatchSize = origBatch
		FTSBackfillBatchPause = origPause
	})

	films := []model.FilmIndex{
		{FilmIndexIdentity: model.FilmIndexIdentity{Mid: 1, FirstSourceId: "src1"}, FilmIndexContent: model.FilmIndexContent{Name: "流浪地球"}},
		{FilmIndexIdentity: model.FilmIndexIdentity{Mid: 2, FirstSourceId: "src1"}, FilmIndexContent: model.FilmIndexContent{Name: "狂飙"}},
		{FilmIndexIdentity: model.FilmIndexIdentity{Mid: 3, FirstSourceId: "src1"}, FilmIndexContent: model.FilmIndexContent{Name: "三体"}},
		{FilmIndexIdentity: model.FilmIndexIdentity{Mid: 4, FirstSourceId: "src1"}, FilmIndexContent: model.FilmIndexContent{Name: "已删影片"}},
		{FilmIndexIdentity: model.FilmIndexIdentity{Mid: 5, FirstSourceId: "src1"}, FilmIndexContent: model.FilmIndexContent{Name: "繁花"}},
	}
	for _, f := range films {
		if err := gdb.Create(&f).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := gdb.Delete(&model.FilmIndex{}, "mid = ?", int64(4)).Error; err != nil {
		t.Fatal(err)
	}

	// Simulate interrupted checkpoint at mid=2
	if err := shared.SaveFilmNameFTSBackfillState(gdb, 2, false); err != nil {
		t.Fatal(err)
	}
	if err := shared.UpsertFilmNameFTSTx(gdb, []model.FilmNameFTS{{Mid: 1, Name: "流浪地球"}, {Mid: 2, Name: "狂飙"}}); err != nil {
		t.Fatal(err)
	}
	if shared.IsFilmNameFTSBackfillReady(gdb) {
		t.Fatalf("expected backfill not ready yet")
	}

	// Test collect-yield path: first check returns collecting=true, then false
	var checks atomic.Int32
	isCollecting := func() bool {
		return checks.Add(1) == 1
	}

	processed, err := BackfillFilmNameFTS(context.Background(), gdb, isCollecting)
	if err != nil {
		t.Fatalf("backfill failed: %v", err)
	}
	if processed != 2 {
		t.Fatalf("expected 2 resumed non-deleted films (mid 3 & 5), got %d", processed)
	}
	if checks.Load() < 2 {
		t.Fatalf("expected backfill to yield check collecting hook")
	}
	if !shared.IsFilmNameFTSBackfillReady(gdb) {
		t.Fatalf("expected backfill state marked ready")
	}

	var ftsCount int64
	gdb.Model(&model.FilmNameFTS{}).Count(&ftsCount)
	if ftsCount != 4 {
		t.Fatalf("expected 4 rows in film_name_fts (excluding soft-deleted mid=4), got %d", ftsCount)
	}
	var deletedFTS int64
	gdb.Model(&model.FilmNameFTS{}).Where("mid = ?", 4).Count(&deletedFTS)
	if deletedFTS != 0 {
		t.Fatalf("soft-deleted film mid=4 should not exist in film_name_fts")
	}

	// Verify DeleteFilmCascadeTx also removes from film_name_fts
	if err := gdb.Transaction(func(tx *gorm.DB) error {
		return DeleteFilmCascadeTx(tx, []int64{3})
	}); err != nil {
		t.Fatalf("cascade delete failed: %v", err)
	}
	var leftMid3 int64
	gdb.Model(&model.FilmNameFTS{}).Where("mid = ?", 3).Count(&leftMid3)
	if leftMid3 != 0 {
		t.Fatalf("expected mid=3 deleted from film_name_fts after cascade delete")
	}
}

func TestExecDDLWithRetry(t *testing.T) {
	origWait := ddlRetryWait
	ddlRetryWait = time.Millisecond
	t.Cleanup(func() { ddlRetryWait = origWait })

	var attempts atomic.Int32
	err := execDDLWithRetry(context.Background(), func() error {
		if attempts.Add(1) < 3 {
			return &mysqldriver.MySQLError{Number: 1205, Message: "Lock wait timeout exceeded"}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected retry to succeed after lock wait timeout, got %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}

	var nonRetryAttempts atomic.Int32
	dupErr := &mysqldriver.MySQLError{Number: 1061, Message: "Duplicate key name"}
	err = execDDLWithRetry(context.Background(), func() error {
		nonRetryAttempts.Add(1)
		return dupErr
	})
	if !errors.Is(err, dupErr) {
		t.Fatalf("expected non-retryable error returned immediately, got %v", err)
	}
	if nonRetryAttempts.Load() != 1 {
		t.Fatalf("expected 1 attempt for non-retryable error, got %d", nonRetryAttempts.Load())
	}
}
