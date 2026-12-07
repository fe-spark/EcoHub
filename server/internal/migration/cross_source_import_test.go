package migration

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	"server/internal/model"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMigrateCrossSourceImport_SQLiteIdempotent(t *testing.T) {
	dsn := fmt.Sprintf("file:mig_cross_%d_%d?mode=memory&cache=shared", time.Now().UnixNano(), rand.Intn(100000))
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := gdb.Exec("CREATE TABLE film_index (mid INTEGER PRIMARY KEY, first_source_id TEXT, name TEXT, deleted_at DATETIME)").Error; err != nil {
		t.Fatalf("seed legacy film_index: %v", err)
	}
	if err := gdb.Exec("INSERT INTO film_index (mid, first_source_id, name) VALUES (1, 'src1', '存量影片')").Error; err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}

	if err := migrateCrossSourceImport(gdb); err != nil {
		t.Fatalf("first migration failed: %v", err)
	}
	// Idempotent second run
	if err := migrateCrossSourceImport(gdb); err != nil {
		t.Fatalf("second migration failed: %v", err)
	}

	if !gdb.Migrator().HasColumn(&model.FilmIndex{}, "import_source_id") {
		t.Fatalf("expected import_source_id column added")
	}
	if !gdb.Migrator().HasColumn(&model.FilmIndex{}, "import_source_mid") {
		t.Fatalf("expected import_source_mid column added")
	}
	if !gdb.Migrator().HasColumn(&model.FilmIndex{}, "import_auto_sync") {
		t.Fatalf("expected import_auto_sync column added")
	}
	var legacyAutoSync int
	if err := gdb.Raw("SELECT import_auto_sync FROM film_index WHERE mid = 1").Scan(&legacyAutoSync).Error; err != nil || legacyAutoSync != 1 {
		t.Fatalf("expected legacy row import_auto_sync default 1, got %d err=%v", legacyAutoSync, err)
	}
	if !gdb.Migrator().HasColumn(&model.FilmIndex{}, "import_sync_lines") {
		t.Fatalf("expected import_sync_lines column added")
	}
	if !gdb.Migrator().HasTable(model.TableFilmNameFTS) {
		t.Fatalf("expected film_name_fts table created")
	}
	if !gdb.Migrator().HasTable(model.TableFilmNameFTSState) {
		t.Fatalf("expected fts_backfill_state table created")
	}
}
