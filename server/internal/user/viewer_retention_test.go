package user

import (
	"fmt"
	"testing"
	"time"

	"server/internal/infra/db"
	"server/internal/model"

	"gorm.io/gorm"
)

func retentionDB(t *testing.T) *gorm.DB {
	t.Helper()
	oldDB, oldRedis := db.Mdb, db.Rdb
	conn, r := setupUserServiceTestDB(t)
	sql, err := conn.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Rdb.Close(); r.Close(); sql.Close(); db.Mdb, db.Rdb = oldDB, oldRedis })
	if err := conn.AutoMigrate(&model.ViewerSettings{}, &model.WatchProgress{}, &model.Favorite{}, &model.ViewerInvite{}, &model.ViewerSubscription{}); err != nil {
		t.Fatal(err)
	}
	return conn
}

func TestAutoCleanupExpiredData(t *testing.T) {
	conn := retentionDB(t)
	now := time.Now()
	oldSub := now.AddDate(0, 0, -(defaultSubscriptionDays + 5))
	oldHist := now.AddDate(0, 0, -(defaultHistoryDays + 5))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var rows []model.WatchProgress
	for i := 1; i <= 505; i++ {
		stamp := oldHist
		if i > 5 {
			stamp = now
		}
		rows = append(rows, model.WatchProgress{UserID: 12, Mid: int64(i), UpdatedAt: stamp})
	}
	rows = append(rows, model.WatchProgress{UserID: 13, Mid: 1, UpdatedAt: now})
	must(conn.CreateInBatches(rows, 50).Error)
	must(conn.Create(&[]model.ViewerSubscription{{UserID: 12, Digest: "expired", ExpiresAt: &oldSub}, {UserID: 13, Digest: "valid"}}).Error)
	must(runCleanup(conn, now))

	var histCount int64
	must(conn.Model(&model.WatchProgress{}).Where("user_id = ?", 12).Count(&histCount).Error)
	if histCount != defaultHistoryLimit {
		t.Fatalf("expected user 12 history trimmed to %d, got %d", defaultHistoryLimit, histCount)
	}
	var keptSub []uint
	must(conn.Model(&model.ViewerSubscription{}).Pluck("user_id", &keptSub).Error)
	if fmt.Sprint(keptSub) != "[13]" {
		t.Fatalf("expected only valid subscription kept, got %v", keptSub)
	}
}

func TestDeviceMappingPruned(t *testing.T) {
	retentionDB(t)
	for _, token := range []string{"one", "two", "three"} {
		if err := saveDeviceSession(token, 21, token, token); err != nil {
			t.Fatal(err)
		}
	}
	check := func(n int64) {
		for _, key := range sessionKeys(21)[1:] {
			if got, err := db.Rdb.HLen(db.Cxt, key).Result(); err != nil || got != n {
				t.Fatal(key, got, err)
			}
		}
	}
	check(3)
	if err := RevokeUserToken(21, 0, "one"); err != nil {
		t.Fatal(err)
	}
	check(2)
	if err := RevokeUserToken(21, 0, "two"); err != nil {
		t.Fatal(err)
	}
	check(1)
	if err := RevokeUserToken(21, 0, "three"); err != nil {
		t.Fatal(err)
	}
	check(0)
}
