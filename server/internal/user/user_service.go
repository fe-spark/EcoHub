package user

import (
	"errors"
	"log"
	"strings"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/utils"

	"gorm.io/gorm"
)

type UserService struct{}

var UserSvc = new(UserService)

// UserLogin 用户登录
func (s *UserService) UserLogin(account, password string) (token string, err error) {
	return s.UserLoginOnDevice(account, password, "")
}

func (s *UserService) UserLoginOnDevice(account, password, deviceID string) (token string, err error) {
	return s.loginOnDevice(account, password, deviceID, "")
}

func (s *UserService) loginOnDevice(account, password, deviceID, label string) (token string, err error) {
	// 根据 username 或 email 查询用户信息
	u, err := GetUserByNameOrEmail(account)
	if err != nil {
		return "", err
	}
	if u == nil {
		return "", errors.New("用户名或密码错误")
	}
	// 校验用户信息, 执行账号密码校验逻辑
	matched, needsUpgrade := utils.VerifyPassword(password, u.Salt, u.Password)
	if !matched {
		return "", errors.New("用户名或密码错误")
	}
	if u.Status != 0 {
		return "", errors.New("账号已被禁用")
	}
	updates := map[string]any{"last_login_at": time.Now()}
	if needsUpgrade {
		if salt, saltErr := utils.GenerateSalt(); saltErr == nil {
			if hash := utils.PasswordEncrypt(password, salt); hash != "" {
				updates["salt"], updates["password"] = salt, hash
			}
		}
	}
	err = withAccountLock(db.Mdb, u.ID, func(tx *gorm.DB) error {
		var current model.User
		if err := tx.First(&current, u.ID).Error; err != nil {
			return err
		}
		if current.Status != 0 || current.Password != u.Password || current.Salt != u.Salt {
			return errors.New("账号状态已变化，请重新登录")
		}
		token, err = utils.GenToken(current.ID, current.UserName, current.Role)
		if err != nil {
			return err
		}
		previousLogin := current.LastLoginAt
		if err := tx.Model(&model.User{}).Where("id = ?", current.ID).UpdateColumns(updates).Error; err != nil {
			return err
		}
		if err := saveDeviceSession(token, current.ID, deviceID, label); err != nil {
			// A failed session must not count as a login. Salt/password re-hash is equivalent to the same password and stays safe.
			if restoreErr := tx.Model(&model.User{}).Where("id = ?", current.ID).UpdateColumn("last_login_at", previousLogin).Error; restoreErr != nil {
				return errors.Join(err, restoreErr)
			}
			return err
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return
}

// UserLogout 用户退出登录（访客仅注销当前设备令牌，非访客清除单点令牌）
func (s *UserService) UserLogout(id uint, role int, token string) error {
	return RevokeUserToken(id, role, token)
}

// ClearUserSessions 强制失效指定用户的全部登录会话（封禁/改密/改角色等场景）
func (s *UserService) ClearUserSessions(id uint) error {
	return ClearUserToken(id)
}

// VerifyToken 校验用户令牌在 Redis 中的状态
func (s *UserService) VerifyToken(userID uint, role int, token string) (TokenCheckStatus, error) {
	return CheckUserToken(userID, role, token)
}

// AccountGate 读取账号状态和角色。鉴权以库里的值为准，不信 JWT 里的旧角色。
func (s *UserService) AccountGate(userID uint) (status int, role int, err error) {
	return UserAccountGate(userID)
}

// GetUserInfo 获取用户基本信息
func (s *UserService) GetUserInfo(id uint) (model.UserInfoVo, error) {
	u, err := GetUserById(id)
	if err != nil {
		return model.UserInfoVo{}, err
	}
	if u.ID == 0 {
		return model.UserInfoVo{}, errors.New("用户不存在")
	}
	return buildUserInfoVo(u), nil
}

// VerifyUserPassword 校验密码
func (s *UserService) VerifyUserPassword(id uint, password string) bool {
	if id == 0 || password == "" {
		return false
	}
	// 获取当前登录的用户全部信息
	u, err := GetUserById(id)
	if err != nil || u.ID == 0 || u.Password == "" {
		return false
	}
	// 校验密码是否正确
	matched, _ := utils.VerifyPassword(password, u.Salt, u.Password)
	return matched
}

// GetUserPage 用户分页
func (s *UserService) GetUserPage(page *dto.Page, userName string, role, status int) ([]model.UserInfoVo, error) {
	list, err := GetUserPage(page, userName, role, status)
	if err != nil {
		return nil, err
	}
	voList := make([]model.UserInfoVo, 0, len(list))
	ids := make([]uint, 0, len(list))
	for _, u := range list {
		voList = append(voList, buildUserInfoVo(u))
		ids = append(ids, u.ID)
	}
	if len(ids) > 0 && db.Mdb != nil && db.Mdb.Migrator().HasTable(&model.ViewerSubscription{}) {
		var subs []model.ViewerSubscription
		if err := db.Mdb.Select("user_id", "expires_at").Where("user_id IN ?", ids).Find(&subs).Error; err == nil {
			byUser := make(map[uint]model.ViewerSubscription, len(subs))
			for _, sub := range subs {
				byUser[sub.UserID] = sub
			}
			for i := range voList {
				if sub, ok := byUser[voList[i].Id]; ok {
					voList[i].HasSubscription = true
					voList[i].SubscriptionExpiresAt = sub.ExpiresAt
				}
			}
		}
	}
	return voList, nil
}

// AddUser 添加用户
func (s *UserService) AddUser(u model.User) error {
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	salt, err := utils.GenerateSalt()
	if err != nil {
		return err
	}
	u.Salt = salt
	if u.Email != "" {
		u.Email, err = normalizeEmail(u.Email)
		if err != nil {
			return err
		}
	}
	u.RegistrationSource = model.RegistrationSourceAdmin
	u.DeviceLimit = model.DefaultDeviceLimit
	u.Password = utils.PasswordEncrypt(u.Password, u.Salt)
	if u.Password == "" {
		return errors.New("无法生成密码哈希")
	}
	return db.Mdb.Transaction(func(tx *gorm.DB) error {
		if _, err := lockViewerSettings(tx); err != nil {
			return err
		}
		if err := checkAccountLimit(tx); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.User{}).Where("user_name = ? OR email = ?", u.UserName, u.UserName).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errNameTaken
		}
		if u.Email != "" {
			if err := checkEmailAvailable(tx, u.Email, 0); err != nil {
				return err
			}
		}
		return tx.Create(&u).Error
	})
}

// UpdateProfile 个人资料修改（含修改密码的原密码校验）
func (s *UserService) UpdateProfile(userID uint, req model.UserUpdatePayload) error {
	req.ID = userID
	req.Role = nil
	req.Status = nil
	return s.UpdateUser(userID, model.UserRoleViewer, req)
}

func verifyCurrentPassword(u model.User, password *string) error {
	if password == nil || *password == "" {
		return errors.New("必须提供原密码")
	}
	if matched, _ := utils.VerifyPassword(*password, u.Salt, u.Password); !matched {
		return errors.New("原密码校验失败，请核对后重试")
	}
	return nil
}

// UpdateUser 更新用户。operatorID、operatorRole 为当前登录人。
func (s *UserService) UpdateUser(operatorID uint, operatorRole int, req model.UserUpdatePayload) error {
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	if req.Role != nil && *req.Role == model.UserRoleNormal {
		role := model.UserRoleViewer
		req.Role = &role
	}
	return updateUser(db.Mdb, operatorID, operatorRole, req, nil)
}

func updateUser(conn *gorm.DB, operatorID uint, operatorRole int, req model.UserUpdatePayload, extra func(*gorm.DB) error) error {
	if req.Email != nil {
		if *req.Email != "" {
			email, err := normalizeEmail(*req.Email)
			if err != nil {
				return err
			}
			req.Email = &email
		}
	}
	var oldUser model.User
	if err := conn.First(&oldUser, req.ID).Error; err != nil {
		return err
	}
	if oldUser.ID == 0 {
		return errors.New("用户不存在")
	}
	if msg := model.CheckUserUpdate(operatorID, operatorRole, oldUser.ID, oldUser.UserName, oldUser.Role, oldUser.Status, req.Role, req.Status); msg != "" {
		return errors.New(msg)
	}
	self := operatorID == oldUser.ID
	builtin := model.IsBuiltinAccount(oldUser.ID, oldUser.UserName)
	admin := model.IsAdmin(oldUser.ID, oldUser.Role)
	promoting := req.Role != nil && *req.Role == model.UserRoleAdmin && !admin
	if builtin && !self && req.Password != nil && *req.Password != "" {
		return errors.New("默认超级管理员密码仅允许本人修改")
	}
	if (promoting || (admin && !self)) && operatorID != config.UserIdInitialVal {
		return errors.New("仅超级管理员可管理其他管理员账号")
	}
	if admin && req.Role != nil && *req.Role != oldUser.Role && operatorID != config.UserIdInitialVal {
		return errors.New("仅超级管理员可变更管理员角色")
	}
	if self && oldUser.Status != 0 {
		return errors.New("账号不可用")
	}
	u := oldUser
	emailChanged := req.Email != nil && !strings.EqualFold(*req.Email, cleanMailbox(oldUser.Email))
	builtinEmailChanged := builtin && emailChanged
	passwordChanged := req.Password != nil && *req.Password != ""
	if passwordChanged && !validAccountPassword(*req.Password) {
		return errInvalidPassword
	}
	if builtinEmailChanged || (passwordChanged && (self || admin || promoting)) {
		actor := oldUser
		if !self {
			actor = model.User{}
			if err := conn.First(&actor, operatorID).Error; err != nil {
				return err
			}
			if actor.ID != config.UserIdInitialVal || actor.Status != 0 {
				return errors.New("仅超级管理员可重置管理员密码")
			}
		}
		if err := verifyCurrentPassword(actor, req.OldPassword); err != nil {
			return err
		}
	}

	if emailChanged {
		u.Email = *req.Email
	}
	if req.NickName != nil {
		u.NickName = *req.NickName
	}
	if req.Avatar != nil {
		u.Avatar = *req.Avatar
	}
	if req.Status != nil {
		u.Status = *req.Status
	}
	roleChanged := false
	if req.Role != nil {
		if *req.Role != oldUser.Role {
			roleChanged = true
		}
		u.Role = *req.Role
	}
	// 默认超级管理员锁定角色，且密码仅允许本人修改。
	if builtin {
		u.Role = model.UserRoleAdmin
		roleChanged = false
	}
	// 如果修改了密码，需要重新加密
	if passwordChanged {
		newSalt, err := utils.GenerateSalt()
		if err != nil {
			return err
		}
		u.Salt = newSalt
		u.Password = utils.PasswordEncrypt(*req.Password, u.Salt)
	}
	if u.Password == "" {
		return errors.New("无法生成密码哈希")
	}
	return withAccountLock(conn, u.ID, func(c *gorm.DB) error {
		var current model.User
		if err := c.First(&current, u.ID).Error; err != nil {
			return err
		}
		if current.Password != oldUser.Password || current.Role != oldUser.Role || current.Status != oldUser.Status || current.Email != oldUser.Email || current.NickName != oldUser.NickName || current.Avatar != oldUser.Avatar {
			return errors.New("账号信息已变化，请刷新后重试")
		}
		if emailChanged && u.Email != "" {
			if err := checkEmailAvailable(c, u.Email, u.ID); err != nil {
				return err
			}
		}
		// Fail closed if Redis is unavailable, before starting the transaction.
		needRevoke := passwordChanged || builtinEmailChanged || u.Status == 1 || roleChanged
		if needRevoke && db.Rdb == nil {
			return errors.New("登录状态不可用")
		}
		err := c.Transaction(func(tx *gorm.DB) error {
			if emailChanged && u.Email != "" {
				if _, err := lockViewerSettings(tx); err != nil {
					return err
				}
				if err := checkEmailAvailable(tx, u.Email, u.ID); err != nil {
					return err
				}
			}
			if err := updateUserInfo(tx, u); err != nil {
				return err
			}
			if oldUser.Status == 0 && u.Status == 1 {
				if err := tx.Delete(&model.ViewerSubscription{}, u.ID).Error; err != nil {
					return err
				}
				if err := tx.Model(&model.ViewerSubscriptionRequest{}).
					Where("user_id = ? AND status = ?", u.ID, model.SubscriptionRequestPending).
					Updates(map[string]any{"status": model.SubscriptionRequestRejected, "reject_reason": "账号已被禁用"}).Error; err != nil {
					return err
				}
			}
			if req.Avatar != nil && *req.Avatar == "" {
				if err := tx.Where("user_id = ?", u.ID).Delete(&model.UserAvatar{}).Error; err != nil {
					return err
				}
			}
			if extra != nil {
				return extra(tx)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if needRevoke {
			if revokeErr := ClearUserToken(u.ID); revokeErr != nil {
				log.Printf("[User] 事务提交后清理用户 %d 会话失败: %v", u.ID, revokeErr)
				return revokeErr
			}
		}
		return nil
	})
}

// DeleteUser 删除用户。operatorID、operatorRole 为当前登录人。
func (s *UserService) DeleteUser(operatorID uint, operatorRole int, id uint) error {
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	return withAccountLock(db.Mdb, id, func(tx *gorm.DB) error {
		var user model.User
		if err := tx.First(&user, id).Error; err != nil {
			return err
		}
		if msg := model.CheckUserDelete(operatorID, operatorRole, id, user.UserName); msg != "" {
			return errors.New(msg)
		}
		if model.IsAdmin(id, user.Role) && operatorID != config.UserIdInitialVal {
			return errors.New("仅超级管理员可删除管理员账号")
		}
		if err := ClearUserToken(id); err != nil {
			return err
		}
		return tx.Transaction(func(c *gorm.DB) error { return deleteUser(c, id) })
	})
}

func buildUserInfoVo(u model.User) model.UserInfoVo {
	isAdmin := model.IsAdmin(u.ID, u.Role)
	isVisitor := model.IsVisitorRole(u.Role)
	return model.UserInfoVo{
		Id:                 u.ID,
		UserName:           u.UserName,
		Email:              u.Email,
		NickName:           u.NickName,
		Avatar:             u.Avatar,
		Status:             u.Status,
		IsAdmin:            isAdmin,
		IsVisitor:          isVisitor,
		CanWrite:           model.UserCanWrite(u.Role),
		Builtin:            model.IsBuiltinAccount(u.ID, u.UserName),
		Role:               u.Role,
		RoleName:           model.GetUserRoleName(u.Role),
		InviteID:           u.InviteID,
		CreatedAt:          u.CreatedAt,
		LastLoginAt:        u.LastLoginAt,
		RegistrationSource: u.RegistrationSource,
	}
}
