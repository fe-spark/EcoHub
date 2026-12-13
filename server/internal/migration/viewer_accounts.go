package migration

import (
	"server/internal/config"
	"server/internal/model"

	"gorm.io/gorm"
)

func migrateViewerAccounts(db *gorm.DB) error {
	if !db.Migrator().HasTable(&model.User{}) {
		return nil
	}
	if err := db.AutoMigrate(&model.User{}); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		users := func() *gorm.DB { return tx.Unscoped().Model(&model.User{}) }
		if err := users().Where("id <> ? AND (role IS NULL OR role NOT IN ?)", config.UserIdInitialVal, []int{model.UserRoleAdmin, model.UserRoleViewer}).UpdateColumn("role", model.UserRoleViewer).Error; err != nil {
			return err
		}
		if err := users().Where("id = ? AND (role IS NULL OR role <> ?)", config.UserIdInitialVal, model.UserRoleAdmin).UpdateColumn("role", model.UserRoleAdmin).Error; err != nil {
			return err
		}
		if err := users().Where("registration_source = ? AND invite_id IS NOT NULL", model.RegistrationSourceLegacy).UpdateColumn("registration_source", model.RegistrationSourceInvite).Error; err != nil {
			return err
		}
		if err := users().Where("registration_source = ? AND status = ?", model.RegistrationSourceLegacy, model.UserStatusPendingApproval).UpdateColumn("registration_source", model.RegistrationSourceApproval).Error; err != nil {
			return err
		}
		return users().Where("registration_source = ? AND id = ?", model.RegistrationSourceLegacy, config.UserIdInitialVal).UpdateColumn("registration_source", model.RegistrationSourceAdmin).Error
	})
}
