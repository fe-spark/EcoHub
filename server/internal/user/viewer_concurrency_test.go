package user

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"server/internal/model"
	"server/internal/utils"
)

func TestHistoryTrimSkipsNewerRevisions(t *testing.T) {
	conn := retentionDB(t)
	rows := []model.WatchProgress{{UserID: 21, Mid: 1, Revision: "old"}, {UserID: 21, Mid: 2, Revision: "unchanged"}}
	if err := conn.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := conn.Model(&model.WatchProgress{}).Where("user_id = 21 AND mid = 1").Update("revision", "new").Error; err != nil {
		t.Fatal(err)
	}
	n, err := deleteUnchangedHistory(conn, 21, rows)
	if err != nil || n != 1 {
		t.Fatalf("deleted=%d err=%v", n, err)
	}
	var kept model.WatchProgress
	if err := conn.First(&kept).Error; err != nil || kept.Revision != "new" {
		t.Fatal("new progress lost", err)
	}
}

func TestHistoryCleanupContinuesAfterUserError(t *testing.T) {
	conn := retentionDB(t)
	old := time.Now().AddDate(0, 0, -20)
	rows := []model.WatchProgress{{UserID: 21, Mid: 1, UpdatedAt: old}, {UserID: 22, Mid: 2, UpdatedAt: old}}
	if err := conn.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := conn.Exec("CREATE TRIGGER fail_one BEFORE DELETE ON watch_progresses WHEN OLD.user_id = 21 BEGIN SELECT RAISE(ABORT,'busy'); END").Error; err != nil {
		t.Fatal(err)
	}
	var result cleanupResult
	err := cleanHistory(conn, retentionPolicy{HistoryDays: 1}, time.Now(), &result)
	if err == nil || result.History != 1 {
		t.Fatalf("expected partial failure, got %+v %v", result, err)
	}
}

func TestApprovalQuotaAndInvitePrivacy(t *testing.T) {
	conn := retentionDB(t)
	raw, _ := json.Marshal(retentionPolicy{AccountLimit: 1})
	settings := model.ViewerSettings{ID: 1, RegistrationMode: registrationInvite, Retention: string(raw)}
	if err := conn.Create(&settings).Error; err != nil {
		t.Fatal(err)
	}
	pending := model.User{UserName: "already", Status: model.UserStatusPendingApproval}
	if err := conn.Create(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if err := checkAccountLimit(conn, settings); err != nil {
		t.Fatal(err)
	}
	req := registerRequest{UserName: "already", Email: "someone@example.test", Password: "long-password"}
	if _, err := registerViewer(conn, req); !errors.Is(err, errInvalidInvite) {
		t.Fatal("account existence leaked", err)
	}
	if err := conn.Create(&model.User{UserName: "active"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := checkAccountLimit(conn, settings); !errors.Is(err, errAccountLimit) {
		t.Fatal(err)
	}
}
func TestValidCredentialsOnlyRefundOwnIPAttempt(t *testing.T) {
	const ip = "ip|shared-test"
	for i := 0; i < loginMaxIPFails-1; i++ {
		if !reserveLoginAttempts(ip, "") {
			t.Fatal(i)
		}
	}
	if !reserveLoginAttempts(ip, "known") {
		t.Fatal("last attempt denied")
	}
	releaseLoginAttempt(ip, "known")
	if !reserveLoginAttempts(ip, "") || reserveLoginAttempts(ip, "") {
		t.Fatal("IP failure budget reset")
	}
	loginFailMu.Lock()
	delete(loginFailState, ip)
	loginFailMu.Unlock()
}

func TestLoginDatabaseFailurePreservesPreviousDevice(t *testing.T) {
	conn := retentionDB(t)
	u := model.User{UserName: "device-test", Salt: "legacy", Password: utils.PasswordEncrypt("password-123", "legacy"), Role: model.UserRoleViewer, DeviceLimit: 1}
	if err := conn.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	token, err := UserSvc.UserLoginOnDevice(u.UserName, "password-123", "first")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := conn.Model(&u).UpdateColumn("last_login_at", old).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := UserSvc.UserLoginOnDevice(u.UserName, "password-123", "second"); !errors.Is(err, errDeviceLimit) {
		t.Fatalf("device limit: %v", err)
	}
	var after model.User
	if err := conn.First(&after, u.ID).Error; err != nil || after.LastLoginAt == nil || !after.LastLoginAt.Equal(old) {
		t.Fatalf("rejected device changed login timestamp: %v", err)
	}
	if err := conn.Exec("CREATE TRIGGER fail_login BEFORE UPDATE ON user BEGIN SELECT RAISE(ABORT,'busy'); END").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := UserSvc.loginOnDevice(u.UserName, "password-123", "second", "", true, ""); err == nil {
		t.Fatal("expected DB failure")
	}
	if status, err := CheckUserToken(u.ID, u.Role, token); err != nil || status != TokenValid {
		t.Fatalf("previous session lost: %v %v", status, err)
	}
}
