package migration

import (
	"fmt"
	"strings"

	"server/internal/model"

	"gorm.io/gorm"
)

// migrateCrossSourceImport 在启动迁移阶段只做零阻塞操作（< 1s）：
// 1. film_index 表尾通过 MySQL 8.4 ALGORITHM=INSTANT 新增 import_source_id / import_source_mid；
// 2. 创建独立极窄伴生表 film_name_fts（MySQL 带 FULLTEXT ngram）及回填状态表 fts_backfill_state；
// 注：二级索引 idx_playlist_source_kind_mid、idx_film_index_import_origin 与存量回填均在 HTTP 就绪后后台异步执行。
func migrateCrossSourceImport(gdb *gorm.DB) error {
	if gdb == nil {
		return nil
	}
	isMySQL := gdb.Dialector != nil && gdb.Dialector.Name() == "mysql"

	if gdb.Migrator().HasTable(&model.FilmIndex{}) {
		needSourceId := !gdb.Migrator().HasColumn(&model.FilmIndex{}, "import_source_id")
		needSourceMid := !gdb.Migrator().HasColumn(&model.FilmIndex{}, "import_source_mid")
		needAutoSync := !gdb.Migrator().HasColumn(&model.FilmIndex{}, "import_auto_sync")
		needSyncLines := !gdb.Migrator().HasColumn(&model.FilmIndex{}, "import_sync_lines")
		if needSourceId || needSourceMid || needAutoSync || needSyncLines {
			if isMySQL {
				clauses := make([]string, 0, 4)
				if needSourceId {
					clauses = append(clauses, "ADD COLUMN import_source_id VARCHAR(32) NOT NULL DEFAULT ''")
				}
				if needSourceMid {
					clauses = append(clauses, "ADD COLUMN import_source_mid BIGINT NOT NULL DEFAULT 0")
				}
				if needAutoSync {
					clauses = append(clauses, "ADD COLUMN import_auto_sync TINYINT(1) NOT NULL DEFAULT 1")
				}
				if needSyncLines {
					clauses = append(clauses, "ADD COLUMN import_sync_lines VARCHAR(512) NOT NULL DEFAULT ''")
				}
				sql := fmt.Sprintf("ALTER TABLE %s %s, ALGORITHM=INSTANT", model.TableFilmIndex, strings.Join(clauses, ", "))
				if err := gdb.Exec(sql).Error; err != nil {
					return err
				}
			} else {
				for _, col := range []struct {
					need bool
					name string
				}{
					{needSourceId, "ImportSourceId"},
					{needSourceMid, "ImportSourceMid"},
					{needSyncLines, "ImportSyncLines"},
				} {
					if col.need {
						if err := gdb.Migrator().AddColumn(&model.FilmIndex{}, col.name); err != nil {
							return err
						}
					}
				}
				if needAutoSync {
					sql := fmt.Sprintf("ALTER TABLE %s ADD COLUMN import_auto_sync INTEGER NOT NULL DEFAULT 1", model.TableFilmIndex)
					if err := gdb.Exec(sql).Error; err != nil {
						return err
					}
				}
			}
		}
	}

	if !gdb.Migrator().HasTable(model.TableFilmNameFTS) {
		if isMySQL {
			createSQL := fmt.Sprintf(`
				CREATE TABLE IF NOT EXISTS %s (
					mid BIGINT NOT NULL PRIMARY KEY,
					name VARCHAR(255) NOT NULL,
					FULLTEXT INDEX %s (name) WITH PARSER ngram
				) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4
			`, model.TableFilmNameFTS, model.FilmNameFTSIndex)
			if err := gdb.Exec(createSQL).Error; err != nil {
				return err
			}
		} else {
			if err := gdb.AutoMigrate(&model.FilmNameFTS{}); err != nil {
				return err
			}
		}
	}

	if err := gdb.AutoMigrate(&model.FilmNameFTSState{}); err != nil {
		return err
	}
	return nil
}
