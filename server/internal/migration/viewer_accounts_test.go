package migration

import (
	"testing"

	"server/internal/config"
	"server/internal/model"
	"server/internal/testutil"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestMigrateViewerAccounts(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE user (id integer PRIMARY KEY, role integer, status integer, invite_id integer)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO user (id, role, status, invite_id) VALUES (?, 0, 0, NULL), (20, 1, 0, NULL), (21, 0, 0, NULL), (22, 2, 0, 50), (23, 3, 2, NULL)", config.UserIdInitialVal).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migrateViewerAccounts(db); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		id     uint
		role   int
		source string
	}{
		{config.UserIdInitialVal, model.UserRoleAdmin, model.RegistrationSourceAdmin},
		{20, model.UserRoleAdmin, model.RegistrationSourceLegacy},
		{21, model.UserRoleViewer, model.RegistrationSourceLegacy},
		{22, model.UserRoleViewer, model.RegistrationSourceInvite},
		{23, model.UserRoleViewer, model.RegistrationSourceApproval},
	}
	for _, row := range rows {
		var stored model.User
		if err := db.First(&stored, row.id).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Role != row.role || stored.RegistrationSource != row.source || stored.DeviceLimit != model.DefaultDeviceLimit {
			t.Fatalf("user %d: unexpected role %d, source %q, limit %d", row.id, stored.Role, stored.RegistrationSource, stored.DeviceLimit)
		}
	}
}
