package user

import (
	"errors"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/testutil"
	"server/internal/utils"
)

func TestUserService_VerifyUserPassword_EdgeCases(t *testing.T) {
	// 1. 非法 ID
	if UserSvc.VerifyUserPassword(0, "123456") {
		t.Errorf("id 为 0 时应返回 false")
	}

	// 2. 空密码
	if UserSvc.VerifyUserPassword(1, "") {
		t.Errorf("密码为空时应返回 false")
	}

	// 3. 数据库未就绪 (db.Mdb 为 nil)
	origMdb := db.Mdb
	db.Mdb = nil
	defer func() {
		db.Mdb = origMdb
	}()

	if UserSvc.VerifyUserPassword(1, "123456") {
		t.Errorf("db.Mdb 为 nil 时应返回 false")
	}
}

func setupUserServiceTestDB(t *testing.T) (*gorm.DB, *miniredis.Miniredis) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	db.Rdb = rdb

	dsn := testutil.MemDSN(t)
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := gdb.AutoMigrate(&model.User{}, &model.ViewerSettings{}); err != nil {
		t.Fatalf("migrate schema: %v", err)
	}
	db.Mdb = gdb
	return gdb, mr
}

func TestUserService_TokenLifecycleOnUpdateAndLogout(t *testing.T) {
	origMdb := db.Mdb
	origRdb := db.Rdb
	defer func() {
		db.Mdb = origMdb
		db.Rdb = origRdb
	}()

	gdb, mr := setupUserServiceTestDB(t)
	defer mr.Close()

	oldPwd := "oldpassword"
	u := model.User{
		UserName: "test_admin",
		Password: utils.PasswordEncrypt(oldPwd, "randomsalt"),
		Salt:     "randomsalt",
		Status:   0,
		Role:     model.UserRoleAdmin,
	}
	if err := gdb.Create(&u).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	// 1. 登录写入单点 Token
	if err := SaveUserToken("initial_token", u.ID, u.Role); err != nil {
		t.Fatalf("save token: %v", err)
	}
	if status, err := CheckUserToken(u.ID, u.Role, "initial_token"); err != nil || status != TokenValid {
		t.Fatalf("expected initial_token valid, got status=%v err=%v", status, err)
	}

	// 2. 普通修改（仅更新昵称），Token 应该保持有效
	newNick := "NewNick"
	err := UserSvc.UpdateUser(u.ID, u.Role, model.UserUpdatePayload{
		ID:       u.ID,
		NickName: &newNick,
	})
	if err != nil {
		t.Fatalf("update nick: %v", err)
	}
	if status, err := CheckUserToken(u.ID, u.Role, "initial_token"); err != nil || status != TokenValid {
		t.Fatalf("token should remain after nickname update, got status=%v err=%v", status, err)
	}

	// 清令牌失败时不改密码，旧令牌保持有效。
	testRdb := db.Rdb
	db.Rdb = nil
	blockedPwd := "should-not-apply"
	if err := UserSvc.UpdateUser(u.ID, u.Role, model.UserUpdatePayload{
		ID:          u.ID,
		Password:    &blockedPwd,
		OldPassword: &oldPwd,
	}); err == nil {
		t.Fatal("expected password update to fail when token store is unavailable")
	}
	db.Rdb = testRdb
	var stored model.User
	if err := gdb.First(&stored, u.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Password != u.Password {
		t.Fatalf("password changed despite token clear failure: %q", stored.Password)
	}
	if status, err := CheckUserToken(u.ID, u.Role, "initial_token"); err != nil || status != TokenValid {
		t.Fatalf("token should remain when password update is rejected, got status=%v err=%v", status, err)
	}

	// 3. 修改密码，必须清除 Token（强制全设备重新登录）
	newPwd := "newpassword123"
	err = UserSvc.UpdateUser(u.ID, u.Role, model.UserUpdatePayload{
		ID:          u.ID,
		Password:    &newPwd,
		OldPassword: &oldPwd,
	})
	if err != nil {
		t.Fatalf("update password: %v", err)
	}
	if status, err := CheckUserToken(u.ID, u.Role, "initial_token"); err != nil || status != TokenMissing {
		t.Fatalf("token should be cleared after password change, got status=%v err=%v", status, err)
	}

	// 4. 再次登录后注销，必须清除 Token
	if err := SaveUserToken("second_token", u.ID, u.Role); err != nil {
		t.Fatalf("save second token: %v", err)
	}
	if err := UserSvc.UserLogout(u.ID, u.Role, "second_token"); err != nil {
		t.Fatalf("logout failed: %v", err)
	}
	if status, err := CheckUserToken(u.ID, u.Role, "second_token"); err != nil || status != TokenMissing {
		t.Fatalf("token should be cleared after logout, got status=%v err=%v", status, err)
	}
}

func TestUserService_BuiltinAdminPasswordProtection(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	origRdb := db.Rdb
	origMdb := db.Mdb
	defer func() {
		db.Rdb = origRdb
		db.Mdb = origMdb
	}()
	db.Rdb = redis.NewClient(&redis.Options{Addr: mr.Addr()})
	gdb, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	_ = gdb.AutoMigrate(&model.User{})
	db.Mdb = gdb

	oldPwd := "rootpassword"
	root := model.User{
		Model:    gorm.Model{ID: config.UserIdInitialVal},
		UserName: "admin",
		Password: utils.PasswordEncrypt(oldPwd, "rootsalt"),
		Salt:     "rootsalt",
		Role:     model.UserRoleAdmin,
		Status:   0,
	}
	gdb.Create(&root)

	newPwd := "hacked123"
	err = UserSvc.UpdateUser(10001, model.UserRoleAdmin, model.UserUpdatePayload{
		ID:       config.UserIdInitialVal,
		Password: &newPwd,
	})
	if err == nil || !strings.Contains(err.Error(), "默认超级管理员密码仅允许本人修改") {
		t.Fatalf("expected error on another admin modifying root password, got: %v", err)
	}

	rootUpdate := model.UserUpdatePayload{
		ID:       config.UserIdInitialVal,
		Password: &newPwd,
	}
	if err := UserSvc.UpdateUser(root.ID, root.Role, rootUpdate); err == nil || !strings.Contains(err.Error(), "必须提供原密码") {
		t.Fatalf("expected missing old password to be rejected, got: %v", err)
	}
	wrong := "incorrect"
	rootUpdate.OldPassword = &wrong
	if err := UserSvc.UpdateUser(root.ID, root.Role, rootUpdate); err == nil || !strings.Contains(err.Error(), "原密码校验失败") {
		t.Fatalf("expected incorrect old password to be rejected, got: %v", err)
	}
	rootUpdate.OldPassword = &oldPwd
	err = UserSvc.UpdateUser(root.ID, root.Role, rootUpdate)
	if err != nil {
		t.Fatalf("expected root admin self password update to succeed, got: %v", err)
	}

	var stored model.User
	if err := gdb.First(&stored, config.UserIdInitialVal).Error; err != nil {
		t.Fatalf("query updated user: %v", err)
	}
	if stored.Password == root.Password || stored.Password == "" {
		t.Fatalf("password should be updated and hashed, got %q", stored.Password)
	}
	if stored.Salt == "rootsalt" || stored.Salt == "" {
		t.Fatalf("salt should be refreshed on password update, got %q", stored.Salt)
	}
	if !UserSvc.VerifyUserPassword(config.UserIdInitialVal, newPwd) {
		t.Fatalf("new password should be verified successfully")
	}
	if status, err := CheckUserToken(config.UserIdInitialVal, model.UserRoleAdmin, "any-token"); err != nil || status != TokenMissing {
		t.Fatalf("token should be cleared after password change, got status=%v err=%v", status, err)
	}
}

func TestViewerPasswordChangeLeavesDatabaseUnchangedIfSessionsCannotBeCleared(t *testing.T) {
	origDB, origRedis := db.Mdb, db.Rdb
	conn, redis := setupUserServiceTestDB(t)
	t.Cleanup(func() { redis.Close(); db.Mdb, db.Rdb = origDB, origRedis })
	oldPassword, newPassword := "original-password", "revised-password"
	u := model.User{
		UserName: "password-owner", Role: model.UserRoleViewer, Salt: "test-salt",
		Password: utils.PasswordEncrypt(oldPassword, "test-salt"),
	}
	if err := conn.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	activeRedis := db.Rdb
	if err := SaveUserToken("old-session", u.ID, u.Role); err != nil {
		t.Fatal(err)
	}
	db.Rdb = nil
	change := model.UserUpdatePayload{Password: &newPassword, OldPassword: &oldPassword}
	err := UserSvc.UpdateProfile(u.ID, change)
	db.Rdb = activeRedis
	if err == nil || !UserSvc.VerifyUserPassword(u.ID, oldPassword) {
		t.Fatal("password must remain unchanged if the sessions cannot be revoked")
	}
	if err := UserSvc.UpdateProfile(u.ID, change); err != nil || !UserSvc.VerifyUserPassword(u.ID, newPassword) {
		t.Fatalf("retry must update the password: %v", err)
	}
	if status, err := CheckUserToken(u.ID, u.Role, "old-session"); err != nil || status != TokenMissing {
		t.Fatalf("old session must be gone after a successful change: status=%v err=%v", status, err)
	}
}

func TestManageOtherAdminBoundaries(t *testing.T) {
	origDB, origRedis := db.Mdb, db.Rdb
	conn, redis := setupUserServiceTestDB(t)
	t.Cleanup(func() { redis.Close(); db.Mdb, db.Rdb = origDB, origRedis })
	password := "original-password"
	root := model.User{Model: gorm.Model{ID: config.UserIdInitialVal}, UserName: "root", Role: model.UserRoleAdmin}
	admin := model.User{Model: gorm.Model{ID: root.ID + 1}, UserName: "admin", Role: model.UserRoleAdmin}
	normal := model.User{Model: gorm.Model{ID: root.ID + 2}, UserName: "viewer", Role: model.UserRoleViewer}
	for _, row := range []*model.User{&root, &admin, &normal} {
		row.Salt, row.Password = "test-salt", utils.PasswordEncrypt(password, "test-salt")
		if err := conn.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Model(&root).Update("email", "Legacy@Example.test").Error; err != nil {
		t.Fatal(err)
	}
	legacyEmail := "legacy@example.test"
	if err := UserSvc.UpdateUser(root.ID, root.Role, model.UserUpdatePayload{ID: root.ID, Email: &legacyEmail}); err != nil {
		t.Fatal(err)
	}
	newPass := "admin-recovery-password"
	if err := conn.Model(&admin).Update("password", utils.PasswordEncrypt("forgotten-password", admin.Salt)).Error; err != nil {
		t.Fatal(err)
	}
	other := "forgotten-password"
	reset := model.UserUpdatePayload{ID: admin.ID, Password: &newPass, OldPassword: &other}
	if err := UserSvc.UpdateUser(root.ID, root.Role, reset); err == nil {
		t.Fatal("target password authorized reset")
	}
	reset.OldPassword = &password
	if err := UserSvc.UpdateUser(root.ID, root.Role, reset); err != nil || !UserSvc.VerifyUserPassword(admin.ID, newPass) {
		t.Fatalf("root password should authorize recovery: %v", err)
	}
	email, disabled, adminRole := "owner@example.test", 1, model.UserRoleAdmin
	for _, change := range []model.UserUpdatePayload{
		{ID: root.ID, Email: &email},
		{ID: root.ID, Status: &disabled},
		{ID: normal.ID, Role: &adminRole},
	} {
		if err := UserSvc.UpdateUser(admin.ID, admin.Role, change); err == nil {
			t.Fatalf("administrator unexpectedly allowed to make protected change to user %d", change.ID)
		}
	}
	if err := UserSvc.UpdateUser(root.ID, root.Role, model.UserUpdatePayload{ID: root.ID, Email: &email}); err == nil {
		t.Fatal("changing the root login email requires its original password")
	}
	if err := UserSvc.UpdateUser(root.ID, root.Role, model.UserUpdatePayload{ID: root.ID, Email: &email, OldPassword: &password}); err != nil {
		t.Fatal(err)
	}
	newNick := "viewer-nick"
	if err := UserSvc.UpdateUser(admin.ID, admin.Role, model.UserUpdatePayload{ID: normal.ID, NickName: &newNick}); err != nil {
		t.Fatalf("administrator should still manage ordinary users: %v", err)
	}
}

func TestUserService_VisitorMultiLoginAndLifecycle(t *testing.T) {
	origMdb := db.Mdb
	origRdb := db.Rdb
	defer func() {
		db.Mdb = origMdb
		db.Rdb = origRdb
	}()

	gdb, mr := setupUserServiceTestDB(t)
	defer mr.Close()

	salt, err := utils.GenerateSalt()
	if err != nil {
		t.Fatalf("generate salt: %v", err)
	}
	visitor := model.User{
		UserName: "guest_multi",
		Password: utils.PasswordEncrypt("guest123", salt),
		Salt:     salt,
		Status:   0,
		Role:     model.UserRoleVisitor,
	}
	if err := gdb.Create(&visitor).Error; err != nil {
		t.Fatalf("create visitor: %v", err)
	}

	// 1. 两个设备先后登录同一访客账号，两者均保持有效
	tokenA, err := UserSvc.UserLogin("guest_multi", "guest123")
	if err != nil {
		t.Fatalf("login device A: %v", err)
	}
	tokenB, err := UserSvc.UserLogin("guest_multi", "guest123")
	if err != nil {
		t.Fatalf("login device B: %v", err)
	}
	if status, err := UserSvc.VerifyToken(visitor.ID, model.UserRoleVisitor, tokenA); err != nil || status != TokenValid {
		t.Fatalf("device A should remain valid after device B login, got status=%v err=%v", status, err)
	}
	if status, err := UserSvc.VerifyToken(visitor.ID, model.UserRoleVisitor, tokenB); err != nil || status != TokenValid {
		t.Fatalf("device B should be valid, got status=%v err=%v", status, err)
	}

	// 2. 设备 A 登出，不影响设备 B
	if err := UserSvc.UserLogout(visitor.ID, model.UserRoleVisitor, tokenA); err != nil {
		t.Fatalf("logout device A: %v", err)
	}
	if status, err := UserSvc.VerifyToken(visitor.ID, model.UserRoleVisitor, tokenA); err != nil || status != TokenMissing {
		t.Fatalf("device A should be missing after logout, got status=%v err=%v", status, err)
	}
	if status, err := UserSvc.VerifyToken(visitor.ID, model.UserRoleVisitor, tokenB); err != nil || status != TokenValid {
		t.Fatalf("device B should stay valid after device A logout, got status=%v err=%v", status, err)
	}

	// 3. 管理员修改访客密码，全部设备立即失效
	tokenC, err := UserSvc.UserLogin("guest_multi", "guest123")
	if err != nil {
		t.Fatalf("login device C: %v", err)
	}
	newPwd := "guest456"
	if err := UserSvc.UpdateUser(config.UserIdInitialVal, model.UserRoleAdmin, model.UserUpdatePayload{
		ID:       visitor.ID,
		Password: &newPwd,
	}); err != nil {
		t.Fatalf("admin update visitor password: %v", err)
	}
	if status, err := UserSvc.VerifyToken(visitor.ID, model.UserRoleVisitor, tokenB); err != nil || status != TokenMissing {
		t.Fatalf("device B should be invalidated after password change, got status=%v err=%v", status, err)
	}
	if status, err := UserSvc.VerifyToken(visitor.ID, model.UserRoleVisitor, tokenC); err != nil || status != TokenMissing {
		t.Fatalf("device C should be invalidated after password change, got status=%v err=%v", status, err)
	}
}

func TestUpdateProfile_WhitespacePasswordDoesNotBypassOldPassword(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	origRdb := db.Rdb
	origMdb := db.Mdb
	defer func() {
		db.Rdb = origRdb
		db.Mdb = origMdb
	}()
	db.Rdb = redis.NewClient(&redis.Options{Addr: mr.Addr()})
	gdb, _ := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	_ = gdb.AutoMigrate(&model.User{})
	db.Mdb = gdb

	spacePwd := "  secret  "
	u := model.User{
		Model:    gorm.Model{ID: 10002},
		UserName: "alice",
		Role:     model.UserRoleAdmin,
		Status:   0,
		Salt:     "test-salt",
		Password: utils.PasswordEncrypt(spacePwd, "test-salt"),
	}
	if err := gdb.Create(&u).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	// 纯空白新密码未提供旧密码时不得跳过校验
	onlySpaces := "   "
	if err := UserSvc.UpdateProfile(u.ID, model.UserUpdatePayload{
		Password: &onlySpaces,
	}); err == nil {
		t.Fatalf("expected whitespace password without oldPassword to be rejected")
	}

	// 带前后空格的旧密码不得被 TrimSpace 破坏
	newPwd := "nextpass123"
	if err := UserSvc.UpdateProfile(u.ID, model.UserUpdatePayload{
		OldPassword: &spacePwd,
		Password:    &newPwd,
	}); err != nil {
		t.Fatalf("expected UpdateProfile with exact space-padded old password to succeed, got: %v", err)
	}
	if !UserSvc.VerifyUserPassword(u.ID, newPwd) {
		t.Fatalf("expected updated password to verify")
	}
}

func TestUpdateUser_TransactionFailurePreservesSessions(t *testing.T) {
	origDB, origRedis := db.Mdb, db.Rdb
	conn, rClient := setupUserServiceTestDB(t)
	t.Cleanup(func() { rClient.Close(); db.Mdb, db.Rdb = origDB, origRedis })

	oldPwd := "original-password"
	u := model.User{
		UserName: "rollback-owner", Role: model.UserRoleViewer, Salt: "test-salt",
		Password: utils.PasswordEncrypt(oldPwd, "test-salt"),
	}
	if err := conn.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	if err := SaveUserToken("keep-session", u.ID, u.Role); err != nil {
		t.Fatal(err)
	}
	newPwd := "next-password"
	err := updateUser(conn, u.ID, u.Role, model.UserUpdatePayload{
		ID:          u.ID,
		Password:    &newPwd,
		OldPassword: &oldPwd,
	}, func(_ *gorm.DB) error {
		return errors.New("simulated avatar write failure")
	})
	if err == nil {
		t.Fatal("expected error from failing transaction hook")
	}
	status, checkErr := CheckUserToken(u.ID, u.Role, "keep-session")
	if checkErr != nil || status != TokenValid {
		t.Fatalf("expected existing Redis session preserved on rollback, got status=%v err=%v", status, checkErr)
	}
}
