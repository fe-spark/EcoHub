package user

import (
	"errors"
	"testing"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestAuthRepo_RedisNilSafety(t *testing.T) {
	origRdb := db.Rdb
	db.Rdb = nil
	defer func() {
		db.Rdb = origRdb
	}()

	if err := SaveUserToken("test-token", 100, model.UserRoleAdmin); err == nil {
		t.Fatal("expected error when db.Rdb is nil")
	}
	if _, err := CheckUserToken(100, model.UserRoleAdmin, "test-token"); err == nil {
		t.Fatal("expected error when db.Rdb is nil")
	}
	if err := RevokeUserToken(100, model.UserRoleVisitor, "test-token"); err == nil {
		t.Fatal("expected error when db.Rdb is nil")
	}
	if err := ClearUserToken(100); err == nil {
		t.Fatal("expected error when db.Rdb is nil")
	}
}

func TestAuthRepo_WithRedis(t *testing.T) {
	origRdb := db.Rdb
	defer func() {
		db.Rdb = origRdb
	}()

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	defer mr.Close()

	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()
	db.Rdb = client

	if err := SaveUserToken("token-123", 42, model.UserRoleNormal); err != nil {
		t.Fatalf("SaveUserToken failed: %v", err)
	}

	status, err := CheckUserToken(42, model.UserRoleNormal, "token-123")
	if err != nil {
		t.Fatalf("CheckUserToken failed: %v", err)
	}
	if status != TokenValid {
		t.Fatalf("expected TokenValid, got %v", status)
	}
	ttl := mr.TTL(sessionKeys(42)[0])
	want := config.AuthTokenExpires * time.Hour
	if ttl <= 0 || ttl > want || want-ttl > time.Minute {
		t.Fatalf("token ttl=%s, want about %s", ttl, want)
	}

	if err := ClearUserToken(42); err != nil {
		t.Fatalf("ClearUserToken failed: %v", err)
	}

	status, err = CheckUserToken(42, model.UserRoleNormal, "token-123")
	if err != nil {
		t.Fatalf("CheckUserToken after clear failed: %v", err)
	}
	if status != TokenMissing {
		t.Fatalf("expected TokenMissing after clear, got %v", status)
	}
}

func TestAuthRepo_DeviceLimitAndBrowserReplacement(t *testing.T) {
	origRdb := db.Rdb
	defer func() {
		db.Rdb = origRdb
	}()

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	defer mr.Close()

	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()
	db.Rdb = client

	// 1. 设备 A 登录
	if err := saveUserSession("token-device-a", 10000, "device-a", 2); err != nil {
		t.Fatalf("SaveUserToken A failed: %v", err)
	}
	status, err := CheckUserToken(10000, model.UserRoleAdmin, "token-device-a")
	if err != nil || status != TokenValid {
		t.Fatalf("CheckUserToken A failed: status=%v err=%v", status, err)
	}

	if err := saveUserSession("token-device-b", 10000, "device-b", 2); err != nil {
		t.Fatalf("SaveUserToken B failed: %v", err)
	}
	if err := saveUserSession("token-device-c", 10000, "device-c", 2); !errors.Is(err, errDeviceLimit) {
		t.Fatalf("third device should be rejected: %v", err)
	}
	if err := saveUserSession("token-device-a-new", 10000, "device-a", 2); err != nil {
		t.Fatalf("existing browser should reuse its slot: %v", err)
	}
	status, err = CheckUserToken(10000, model.UserRoleAdmin, "token-device-a")
	if err != nil || status != TokenMissing {
		t.Fatalf("replaced browser token should be missing, got status=%v err=%v", status, err)
	}
	status, err = CheckUserToken(10000, model.UserRoleAdmin, "token-device-b")
	if err != nil || status != TokenValid {
		t.Fatalf("expected token-device-b valid, got status=%v err=%v", status, err)
	}
	if err := trimUserSessions(10000, 1); err != nil {
		t.Fatal(err)
	}
	if status, err := CheckUserToken(10000, model.UserRoleAdmin, "token-device-b"); err != nil || status != TokenMissing {
		t.Fatalf("oldest device should be removed when lowering the limit: %v %v", status, err)
	}
	if status, err := CheckUserToken(10000, model.UserRoleAdmin, "token-device-a-new"); err != nil || status != TokenValid {
		t.Fatalf("newest session should remain: %v %v", status, err)
	}

	// 3. 注销 / 修改密码清空
	if err := ClearUserToken(10000); err != nil {
		t.Fatalf("ClearUserToken failed: %v", err)
	}
	status, err = CheckUserToken(10000, model.UserRoleAdmin, "token-device-b")
	if err != nil || status != TokenMissing {
		t.Fatalf("expected TokenMissing after clear, got status=%v err=%v", status, err)
	}
}

func TestAuthRepo_VisitorMultiLogin(t *testing.T) {
	origRdb := db.Rdb
	defer func() {
		db.Rdb = origRdb
	}()

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	defer mr.Close()

	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()
	db.Rdb = client

	const visitorID uint = 20001

	// 1. 访客设备 A、B 同时登录，互不顶替
	if err := SaveUserToken("visitor-token-a", visitorID, model.UserRoleVisitor); err != nil {
		t.Fatalf("SaveUserToken A failed: %v", err)
	}
	if err := SaveUserToken("visitor-token-b", visitorID, model.UserRoleVisitor); err != nil {
		t.Fatalf("SaveUserToken B failed: %v", err)
	}

	if status, err := CheckUserToken(visitorID, model.UserRoleVisitor, "visitor-token-a"); err != nil || status != TokenValid {
		t.Fatalf("visitor token A should stay valid, got status=%v err=%v", status, err)
	}
	if status, err := CheckUserToken(visitorID, model.UserRoleVisitor, "visitor-token-b"); err != nil || status != TokenValid {
		t.Fatalf("visitor token B should be valid, got status=%v err=%v", status, err)
	}
	ttl := mr.TTL(sessionKeys(visitorID)[0])
	want := config.AuthTokenExpires * time.Hour
	if ttl <= 0 || ttl > want || want-ttl > time.Minute {
		t.Fatalf("visitor token ttl=%s, want about %s", ttl, want)
	}

	// 2. 设备 A 单独登出，不影响设备 B
	if err := RevokeUserToken(visitorID, model.UserRoleVisitor, "visitor-token-a"); err != nil {
		t.Fatalf("RevokeUserToken A failed: %v", err)
	}
	if status, err := CheckUserToken(visitorID, model.UserRoleVisitor, "visitor-token-a"); err != nil || status != TokenMissing {
		t.Fatalf("visitor token A should be missing after revoke, got status=%v err=%v", status, err)
	}
	if status, err := CheckUserToken(visitorID, model.UserRoleVisitor, "visitor-token-b"); err != nil || status != TokenValid {
		t.Fatalf("visitor token B should remain valid after A revokes, got status=%v err=%v", status, err)
	}

	// 3. 全量清除（改密/封禁/改角色）递增世代号，全部设备立即失效
	if err := ClearUserToken(visitorID); err != nil {
		t.Fatalf("ClearUserToken failed: %v", err)
	}
	if status, err := CheckUserToken(visitorID, model.UserRoleVisitor, "visitor-token-b"); err != nil || status != TokenMissing {
		t.Fatalf("visitor token B should be invalidated after ClearUserToken, got status=%v err=%v", status, err)
	}

	// 4. 新世代重新登录设备 C 有效，旧世代设备 A/B 仍不可用
	if err := SaveUserToken("visitor-token-c", visitorID, model.UserRoleVisitor); err != nil {
		t.Fatalf("SaveUserToken C failed: %v", err)
	}
	if status, err := CheckUserToken(visitorID, model.UserRoleVisitor, "visitor-token-c"); err != nil || status != TokenValid {
		t.Fatalf("visitor token C should be valid, got status=%v err=%v", status, err)
	}
	if status, err := CheckUserToken(visitorID, model.UserRoleVisitor, "visitor-token-b"); err != nil || status != TokenMissing {
		t.Fatalf("old generation visitor token B must remain invalid, got status=%v err=%v", status, err)
	}
}

func TestReplaceOldestDeviceKeepsOtherSessions(t *testing.T) {
	orig := db.Rdb
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	db.Rdb = client
	t.Cleanup(func() { client.Close(); mr.Close(); db.Rdb = orig })
	const id = 12345
	if err := saveDeviceSession("first", id, "device-1", 2, "Edge", false); err != nil {
		t.Fatal(err)
	}
	if err := saveDeviceSession("second", id, "device-2", 2, "Firefox", false); err != nil {
		t.Fatal(err)
	}
	if err := saveDeviceSession("third", id, "device-3", 2, "Chrome", false); !errors.Is(err, errDeviceLimit) {
		t.Fatalf("device should need confirmation to replace another session: %v", err)
	}
	if err := saveDeviceSession("third", id, "device-3", 2, "Chrome", true); err != nil {
		t.Fatal(err)
	}
	for token, want := range map[string]TokenCheckStatus{"first": TokenMissing, "second": TokenValid, "third": TokenValid} {
		if got, err := CheckUserToken(id, model.UserRoleViewer, token); err != nil || want != got {
			t.Fatalf("unexpected session state: %v %v", got, err)
		}
	}
}
