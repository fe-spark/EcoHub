package user

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"

	"gorm.io/gorm"
)

const (
	defaultHistoryLimit     = 500
	defaultHistoryDays      = 180
	defaultFavoriteLimit    = 1000
	defaultAccountLimit     = 500
	defaultInviteDays       = 30
	defaultSubscriptionDays = 30
	cleanupBatch            = 200
)

var errAccountLimit = errors.New("本站账号数量已达上限，请联系管理员")

func checkAccountLimit(tx *gorm.DB) error {
	var count int64
	if err := tx.Model(&model.User{}).Where("id <> ?", config.UserIdInitialVal).Count(&count).Error; err != nil {
		return err
	}
	if count >= defaultAccountLimit {
		return errAccountLimit
	}
	return nil
}

var cleanupLock sync.Mutex

func deleteBatches(q *gorm.DB, key string, target any, count *int64) error {
	for {
		var ids []uint
		if err := q.Session(&gorm.Session{}).Model(target).Order(key).Limit(cleanupBatch).Pluck(key, &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		res := q.Session(&gorm.Session{}).Unscoped().Where(key+" IN ?", ids).Delete(target)
		if res.Error != nil {
			return res.Error
		}
		*count += res.RowsAffected
		if len(ids) < cleanupBatch {
			return nil
		}
	}
}

func trimHistory(tx *gorm.DB, uid uint, limit int, cutoff time.Time) (int, int64, error) {
	if limit == 0 && cutoff.IsZero() {
		return 0, 0, nil
	}
	q := tx.Model(&model.WatchProgress{}).Where("user_id = ?", uid)
	if !cutoff.IsZero() {
		q = q.Where("updated_at < ?", cutoff)
	}
	var rows []model.WatchProgress
	if err := q.Select("mid, revision").Order("updated_at DESC, mid DESC").Offset(limit).Limit(cleanupBatch).Find(&rows).Error; err != nil || len(rows) == 0 {
		return len(rows), 0, err
	}
	deleted, err := deleteUnchangedHistory(tx, uid, rows)
	return len(rows), deleted, err
}

func deleteUnchangedHistory(tx *gorm.DB, uid uint, rows []model.WatchProgress) (int64, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	pairs := make([][]any, 0, len(rows))
	for _, row := range rows {
		pairs = append(pairs, []any{row.Mid, row.Revision})
	}
	if tx.Dialector.Name() == "mysql" {
		ids := make([]int64, len(rows))
		for i, row := range rows {
			ids[i] = row.Mid
		}
		r := tx.Exec("DELETE h FROM "+model.TableWatchProgress+" AS h FORCE INDEX (PRIMARY) WHERE h.user_id = ? AND h.mid IN ? AND (h.mid,h.revision) IN ?", uid, ids, pairs)
		return r.RowsAffected, r.Error
	}
	r := tx.Where("user_id = ? AND (mid, revision) IN ?", uid, pairs).Delete(&model.WatchProgress{})
	return r.RowsAffected, r.Error
}

func cleanHistory(conn *gorm.DB, now time.Time) error {
	var firstErr error
	var after uint
	cutoff := now.AddDate(0, 0, -defaultHistoryDays)
	for {
		var users []uint
		err := conn.Model(&model.WatchProgress{}).
			Where("user_id > ?", after).
			Group("user_id").
			Having("COUNT(*) > ? OR MIN(updated_at) < ?", defaultHistoryLimit, cutoff).
			Order("user_id").
			Limit(cleanupBatch).
			Pluck("user_id", &users).Error
		if err != nil {
			return err
		}
		for _, uid := range users {
			after = uid
			err := trimBatches(conn, uid, 0, cutoff)
			if err == nil {
				err = trimBatches(conn, uid, defaultHistoryLimit, time.Time{})
			}
			if err != nil {
				if conn.Statement.Context.Err() != nil {
					return err
				}
				log.Printf("[Viewer] 历史清理跳过用户 %d: %v", uid, err)
				if firstErr == nil {
					firstErr = err
				}
			}
		}
		if len(users) < cleanupBatch {
			return firstErr
		}
	}
}

func trimBatches(conn *gorm.DB, uid uint, limit int, cutoff time.Time) error {
	emptyDeletes := 0
	for {
		var scanned int
		var deleted int64
		err := conn.Transaction(func(tx *gorm.DB) error {
			var err error
			scanned, deleted, err = trimHistory(tx, uid, limit, cutoff)
			return err
		})
		if err != nil {
			return err
		}
		if scanned < cleanupBatch {
			return nil
		}
		if deleted == 0 {
			emptyDeletes++
			if emptyDeletes >= 3 {
				return nil
			}
		} else {
			emptyDeletes = 0
		}
	}
}

func runCleanup(conn *gorm.DB, now time.Time) error {
	if !cleanupLock.TryLock() {
		return nil
	}
	defer cleanupLock.Unlock()
	long, closeSession := db.OpenLongSession(conn)
	defer closeSession()
	return withViewerLock(long.WithContext(conn.Statement.Context), "cleanup", 0, func(c *gorm.DB) error {
		var count int64
		if err := deleteBatches(c.Where("expires_at < ?", now.AddDate(0, 0, -defaultSubscriptionDays)), "user_id", &model.ViewerSubscription{}, &count); err != nil {
			return err
		}
		if err := cleanInvites(c, now, defaultInviteDays, &count); err != nil {
			return err
		}
		return cleanHistory(c, now)
	})
}

func RunViewerCleanup(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		if conn := db.Mdb; conn != nil {
			if err := runCleanup(conn.WithContext(ctx), time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("[Viewer] 清理失败: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
