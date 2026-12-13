package user

import (
	"errors"
	"sync"
	"testing"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
)

func TestViewerRegistrationInviteAndIndependentSessions(t *testing.T) {
	previousDB, previousRedis := db.Mdb, db.Rdb
	conn, redis := setupUserServiceTestDB(t)
	t.Cleanup(func() {
		_ = db.Rdb.Close()
		redis.Close()
		db.Mdb, db.Rdb = previousDB, previousRedis
	})
	if err := conn.AutoMigrate(&model.ViewerSettings{}, &model.ViewerInvite{}); err != nil {
		t.Fatal(err)
	}
	sql, err := conn.DB()
	if err != nil {
		t.Fatal(err)
	}
	sql.SetMaxOpenConns(1)
	req := registerRequest{Email: "watcher@example.test", UserName: "watcher", Password: "good-test-password", InviteCode: "one-use"}
	if _, err := registerViewer(conn, req); !errors.Is(err, errRegistrationClosed) {
		t.Fatalf("default registration = %v", err)
	}
	if err := conn.Create(&model.ViewerSettings{ID: 1, RegistrationMode: registrationInvite}).Error; err != nil {
		t.Fatal(err)
	}
	expires := time.Now().Add(time.Hour)
	invite := model.ViewerInvite{Digest: tokenDigest(req.InviteCode), MaxUses: 1, ExpiresAt: &expires}
	if err := conn.Create(&invite).Error; err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		user model.User
		err  error
	}
	results := make(chan outcome, 2)
	var workers sync.WaitGroup
	for _, name := range []string{"watcher-one", "watcher-two"} {
		workers.Go(func() {
			u, err := registerViewer(conn, registerRequest{Email: name + "@example.test", UserName: name, Password: req.Password, InviteCode: req.InviteCode})
			results <- outcome{u, err}
		})
	}
	workers.Wait()
	close(results)
	var viewer model.User
	for result := range results {
		if result.err == nil {
			if viewer.ID != 0 {
				t.Fatal("a single invite created more than one account")
			}
			viewer = result.user
		} else if !errors.Is(result.err, errInvalidInvite) {
			t.Fatal(result.err)
		}
	}
	if viewer.Role != model.UserRoleViewer || viewer.InviteID == nil || *viewer.InviteID != invite.ID {
		t.Fatalf("unexpected registration role or invite association (id=%d, role=%d)", viewer.ID, viewer.Role)
	}
	a, err := UserSvc.UserLogin(viewer.UserName, req.Password)
	if err != nil {
		t.Fatal(err)
	}
	b, err := UserSvc.UserLogin(viewer.UserName, req.Password)
	if err != nil || a == b {
		t.Fatal("second device should have its own token")
	}
	if status, err := CheckUserToken(viewer.ID, viewer.Role, a); err != nil || status != TokenValid {
		t.Fatal("logging in on a second device revoked the first")
	}
	if err := ClearUserToken(viewer.ID); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{a, b} {
		if status, err := CheckUserToken(viewer.ID, viewer.Role, token); err != nil || status != TokenMissing {
			t.Fatal("session revocation did not reach all devices")
		}
	}
}

func TestCleanupViewerInvites(t *testing.T) {
	previousDB, previousRedis := db.Mdb, db.Rdb
	conn, redis := setupUserServiceTestDB(t)
	t.Cleanup(func() {
		_ = db.Rdb.Close()
		redis.Close()
		db.Mdb, db.Rdb = previousDB, previousRedis
	})
	if err := conn.AutoMigrate(&model.ViewerInvite{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	old := now.AddDate(0, 0, -31)
	recent := now.AddDate(0, 0, -1)
	invites := []model.ViewerInvite{
		{Digest: "expired", MaxUses: 1, ExpiresAt: &old},
		{Digest: "spent", MaxUses: 1, Uses: 1, InvalidatedAt: &old},
		{Digest: "recent", MaxUses: 1, Uses: 1, InvalidatedAt: &recent},
		{Digest: "active", MaxUses: 1},
		{Digest: "legacy", MaxUses: 1, Revoked: true},
	}
	if err := conn.Create(&invites).Error; err != nil {
		t.Fatal(err)
	}
	if err := cleanupViewerInvites(conn, now); err != nil {
		t.Fatal(err)
	}
	var remaining []model.ViewerInvite
	if err := conn.Order("id").Find(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 3 || remaining[0].Digest != "recent" || remaining[1].Digest != "active" ||
		remaining[2].Digest != "legacy" || remaining[2].InvalidatedAt == nil || !remaining[2].InvalidatedAt.Equal(now) {
		t.Fatalf("unexpected invites after cleanup: %+v", remaining)
	}
}

func TestInviteRotationMarksUnusableCodesForCleanup(t *testing.T) {
	conn := setupUserHandlerTestDB(t)
	if err := conn.AutoMigrate(&model.ViewerInvite{}); err != nil {
		t.Fatal(err)
	}
	oldSecret := config.JwtSecret
	t.Cleanup(func() { config.JwtSecret = oldSecret })
	config.JwtSecret = "old-invitation-signing-key"
	now := time.Now().Truncate(time.Second)
	invite, code, err := newViewerInvite(1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Create(&invite).Error; err != nil {
		t.Fatal(err)
	}
	if status, got := viewerInviteAvailability(invite, now); status != "active" || got != code {
		t.Fatal("fresh invitation must be copyable")
	}
	config.JwtSecret = "new-invitation-signing-key"
	if status, got := viewerInviteAvailability(invite, now); status != "unavailable" || got != "" {
		t.Fatal("key rotation must make the invalid invitation status visible")
	}
	if err := cleanupViewerInvites(conn, now); err != nil {
		t.Fatal(err)
	}
	if err := conn.First(&invite, invite.ID).Error; err != nil || invite.InvalidatedAt == nil {
		t.Fatalf("rotation must record when a code became unusable: %v", err)
	}
	if err := cleanupViewerInvites(conn, now.AddDate(0, 0, 31)); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := conn.Model(&model.ViewerInvite{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("old unusable invitation must be removed: %v", err)
	}
}

func TestWatchProgressRejectsStaleReportsAcrossDevices(t *testing.T) {
	conn := setupUserHandlerTestDB(t)
	if err := conn.AutoMigrate(&model.WatchProgress{}); err != nil {
		t.Fatal(err)
	}
	a := model.WatchProgress{UserID: 1, Mid: 20, Revision: "a", CurrentTime: 10}
	if err := updateWatchProgress(conn, &a, ""); err != nil {
		t.Fatal(err)
	}
	b := model.WatchProgress{UserID: 1, Mid: 20, Revision: "b", CurrentTime: 70}
	if err := updateWatchProgress(conn, &b, "a"); err != nil {
		t.Fatal(err)
	}
	a.CurrentTime = 20
	if err := updateWatchProgress(conn, &a, "a"); !errors.Is(err, errProgressConflict) {
		t.Fatalf("stale update = %v", err)
	}
	if err := updateWatchProgress(conn, &a, ""); !errors.Is(err, errProgressConflict) {
		t.Fatalf("late first update = %v", err)
	}
	c := model.WatchProgress{UserID: 2, Mid: 20, Revision: "c", CurrentTime: 4}
	if err := updateWatchProgress(conn, &c, ""); err != nil {
		t.Fatal(err)
	}
	var stored model.WatchProgress
	if err := conn.Where("user_id = ? AND mid = ?", 1, 20).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Revision != "b" || stored.CurrentTime != 70 {
		t.Fatalf("stored progress = %+v", stored)
	}
}
