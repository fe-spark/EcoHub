package user

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"testing"
	"time"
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
func TestRetentionUpgradeAndCleanup(t *testing.T) {
	conn := retentionDB(t)
	now := time.Now()
	old := now.AddDate(0, 0, -40)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var rows []model.WatchProgress
	for i := 1; i <= 405; i++ {
		stamp := old
		if i > 201 {
			stamp = now
		}
		rows = append(rows, model.WatchProgress{UserID: 12, Mid: int64(i), UpdatedAt: stamp})
	}
	rows = append(rows, model.WatchProgress{UserID: 13, Mid: 1, UpdatedAt: now})
	must(conn.CreateInBatches(rows, 50).Error)
	for _, id := range []uint{config.UserIdInitialVal, 12, 13} {
		status := model.UserStatusPendingApproval
		if id == 13 {
			status = 0
		}
		must(conn.Create(&model.User{Model: gorm.Model{ID: id, UpdatedAt: old}, Status: status, Role: model.UserRoleViewer, RegistrationSource: model.RegistrationSourceApproval}).Error)
	}
	must(conn.Create(&[]model.ViewerSubscription{{UserID: 12, Digest: "expired", ExpiresAt: &old}, {UserID: 13, Digest: "valid"}}).Error)
	result, err := runCleanup(conn, now, false, "")
	must(err)
	if result != (cleanupResult{}) {
		t.Fatal(result)
	}
	p := retentionPolicy{HistoryDays: 30, HistoryLimit: 2, PendingDays: 30, SubscriptionDays: 30}
	raw, _ := json.Marshal(p)
	must(conn.Create(&model.ViewerSettings{ID: 1, Retention: string(raw)}).Error)
	result, err = runCleanup(conn, now, false, "")
	must(err)
	if result != (cleanupResult{}) {
		t.Fatal(result)
	}
	if _, err := runCleanup(conn, now, true, "{}"); err == nil {
		t.Fatal("stale policy accepted")
	}
	result, err = runCleanup(conn, now, true, string(raw))
	must(err)
	if result != (cleanupResult{History: 403, Pending: 1, Subscriptions: 1}) {
		t.Fatal(result)
	}
	var kept []int64
	must(conn.Model(&model.WatchProgress{}).Order("mid").Pluck("mid", &kept).Error)
	if fmt.Sprint(kept) != "[1 404 405]" {
		t.Fatal(kept)
	}
}
func TestRetentionLimits(t *testing.T) {
	conn := retentionDB(t)
	p := retentionPolicy{FavoriteLimit: 2, HistoryLimit: 2, AccountLimit: 1}
	raw, _ := json.Marshal(p)
	settings := model.ViewerSettings{ID: 1, RegistrationMode: registrationPublic, Retention: string(raw)}
	if err := conn.Create(&settings).Error; err != nil {
		t.Fatal(err)
	}
	u := model.User{UserName: "viewer"}
	if err := conn.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	if err := checkAccountLimit(conn, settings); !errors.Is(err, errAccountLimit) {
		t.Fatal(err)
	}
	results := make(chan error, 12)
	for i := 1; i <= 12; i++ {
		go func() { results <- addFavorite(conn, u.ID, int64(i)) }()
	}
	saved := 0
	for range 12 {
		err := <-results
		if err == nil {
			saved++
		} else if !errors.Is(err, errFavoriteLimit) {
			t.Fatal(err)
		}
	}
	if saved != 2 {
		t.Fatal(saved)
	}
	var fav model.Favorite
	if err := conn.First(&fav).Error; err != nil {
		t.Fatal(err)
	}
	if err := addFavorite(conn, u.ID, fav.Mid); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 4; i++ {
		if err := saveProgress(conn, &model.WatchProgress{UserID: u.ID, Mid: int64(i), Revision: "v"}, ""); err != nil {
			t.Fatal(err)
		}
	}
	var ids []int64
	if err := conn.Model(&model.WatchProgress{}).Order("mid").Pluck("mid", &ids).Error; err != nil || fmt.Sprint(ids) != "[3 4]" {
		t.Fatal(ids, err)
	}
}
func TestDeviceMappingPruned(t *testing.T) {
	retentionDB(t)
	for _, token := range []string{"one", "two", "three"} {
		if err := saveDeviceSession(token, 21, token, 2, token, true); err != nil {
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
	check(2)
	if err := trimUserSessions(21, 1); err != nil {
		t.Fatal(err)
	}
	check(1)
	if err := RevokeUserToken(21, 0, "three"); err != nil {
		t.Fatal(err)
	}
	check(0)
}

func TestSeedRetentionDefaults(t *testing.T) {
	conn := retentionDB(t)
	prev := db.Mdb
	db.Mdb = conn
	defer func() { db.Mdb = prev }()
	if err := SeedRetentionDefaults(); err != nil {
		t.Fatal(err)
	}
	s, err := getViewerSettings(conn)
	if err != nil || s.Retention == "" || s.RegistrationMode != registrationClosed {
		t.Fatal(s, err)
	}
	p, err := policyFor(s)
	want := retentionPolicy{HistoryLimit: 500, HistoryDays: 180, FavoriteLimit: 1000, AccountLimit: 500, PendingDays: 15, RejectedDays: 30, InviteDays: 30, SubscriptionDays: 30, Automatic: true}
	if err != nil || p != want || cleanupBatch != 200 || avatarMaxBytes != 65536 || avatarMaxSide != 192 || model.DefaultDeviceLimit != 4 {
		t.Fatal(p, err)
	}
	if err := conn.Model(&s).Update("retention", `{"historyLimit":45}`).Error; err != nil {
		t.Fatal(err)
	}
	if err := SeedRetentionDefaults(); err != nil {
		t.Fatal(err)
	}
	s, err = getViewerSettings(conn)
	if err != nil || s.Retention != `{"historyLimit":45}` {
		t.Fatal(s, err)
	}
}
