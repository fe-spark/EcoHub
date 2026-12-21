package user

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"server/internal/httpx"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	registrationClosed = "closed"
	registrationPublic = "public"
	registrationInvite = "invite"
)

type registerRequest struct {
	ClientDevice *clientDevice `json:"clientDevice"`
	Email        string        `json:"email"`
	EmailCode    string        `json:"emailCode"`
	UserName     string        `json:"userName"`
	Password     string        `json:"password"`
	InviteCode   string        `json:"inviteCode"`
}

var (
	errRegistrationClosed = errors.New("站点暂未开放注册")
	errInvalidInvite      = errors.New("邀请码无效、已过期或已用完")
	errNameTaken          = errors.New("用户名已被使用")
	errInvalidUsername    = errors.New("用户名须为 3 至 32 个字符，仅支持文字、数字、下划线和连字符")
	errInvalidPassword    = errors.New("密码至少 8 个字符，最多 128 字节")
	errInvalidEmail       = errors.New("请输入有效的邮箱地址")
	errEmailTaken         = errors.New("邮箱已被其它账号使用")
)

// Fold common keyboard variants only in email fields, never in passwords.
func cleanMailbox(raw string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch r {
		case '\u200b', '\ufeff', '\u2060', '\u200e', '\u200f':
			return -1
		case '。', '｡':
			return '.'
		}
		if r >= '！' && r <= '～' {
			return r - 0xfee0
		}
		return r
	}, raw))
}

func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(cleanMailbox(raw))
	addr, err := mail.ParseAddress(email)
	local, domain, _ := strings.Cut(email, "@")
	if err != nil || addr.Address != email || len(email) > 254 || len(local) > 64 || !strings.Contains(domain, ".") || strings.ContainsAny(domain, "_[]") {
		return "", errInvalidEmail
	}
	for _, label := range strings.Split(domain, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", errInvalidEmail
		}
	}
	return email, nil
}

// Callers hold the viewer settings lock across the check and the write.
func checkEmailAvailable(tx *gorm.DB, email string, except uint) error {
	var count int64
	condition := "user_name = ? OR email = ?"
	if tx.Dialector.Name() != "mysql" {
		condition = "LOWER(user_name) = ? OR LOWER(email) = ?"
	}
	if err := tx.Model(&model.User{}).Where("id <> ? AND ("+condition+")", except, email, email).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return errEmailTaken
	}
	return nil
}

func validAccountPassword(password string) bool {
	return utf8.RuneCountInString(password) >= 8 && len(password) <= 128 && strings.TrimSpace(password) != ""
}

func lockViewerSettings(tx *gorm.DB) (model.ViewerSettings, error) {
	// Use DO UPDATE id=id instead of INSERT IGNORE + FOR UPDATE to avoid InnoDB S->X / gap-lock deadlocks.
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.Assignments(map[string]any{"id": gorm.Expr("id")}),
	}).Create(&model.ViewerSettings{
		ID: 1, RegistrationMode: registrationClosed,
	}).Error; err != nil {
		return model.ViewerSettings{}, err
	}
	var settings model.ViewerSettings
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&settings, 1).Error
	return settings, err
}

func getViewerSettings(tx *gorm.DB) (model.ViewerSettings, error) {
	settings := model.ViewerSettings{ID: 1, RegistrationMode: registrationClosed}
	err := tx.First(&settings, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return settings, nil
	}
	return settings, err
}

func registerViewer(conn *gorm.DB, req registerRequest) (model.User, error) {
	name := strings.TrimSpace(req.UserName)
	n := utf8.RuneCountInString(name)
	if n < 3 || n > 32 || strings.IndexFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-'
	}) >= 0 {
		return model.User{}, errInvalidUsername
	}
	if !validAccountPassword(req.Password) {
		return model.User{}, errInvalidPassword
	}
	settings, err := getViewerSettings(conn)
	if err != nil {
		return model.User{}, err
	}
	if settings.RegistrationMode == registrationClosed {
		return model.User{}, errRegistrationClosed
	}
	email, err := normalizeEmail(req.Email)
	if err != nil {
		return model.User{}, err
	}
	salt, err := utils.GenerateSalt()
	if err != nil {
		return model.User{}, err
	}
	hash := utils.PasswordEncrypt(req.Password, salt)
	if hash == "" {
		return model.User{}, errors.New("无法生成密码哈希")
	}
	u := model.User{Email: email, UserName: name, NickName: name, Role: model.UserRoleViewer, Salt: salt, Password: hash}
	err = conn.Transaction(func(tx *gorm.DB) error {
		current, err := lockViewerSettings(tx)
		if err != nil {
			return err
		}
		if current.RegistrationMode == registrationClosed {
			return errRegistrationClosed
		}
		if current.RegistrationMode != settings.RegistrationMode {
			return errors.New("注册设置已变更，请刷新后重试")
		}
		if current.RegistrationMode == registrationInvite {
			var invite model.ViewerInvite
			code := strings.ToUpper(strings.TrimSpace(req.InviteCode))
			if err := tx.Where("digest = ?", tokenDigest(code)).First(&invite).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return errInvalidInvite
				}
				return err
			}
			now := time.Now()
			result := tx.Model(&model.ViewerInvite{}).
				Where("id = ? AND revoked = ? AND invalidated_at IS NULL AND uses < max_uses AND (expires_at IS NULL OR expires_at > ?)", invite.ID, false, now).
				UpdateColumns(map[string]any{
					"invalidated_at": gorm.Expr("CASE WHEN uses + 1 >= max_uses THEN ? ELSE invalidated_at END", now),
					"uses":           gorm.Expr("uses + 1"),
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errInvalidInvite
			}
			u.InviteID = &invite.ID
		}
		if err := checkAccountLimit(tx); err != nil {
			return err
		}
		u.RegistrationSource = current.RegistrationMode
		var count int64
		query := tx.Model(&model.User{})
		if tx.Dialector.Name() == "mysql" {
			query = query.Where("user_name = ? OR email = ?", name, name)
		} else {
			query = query.Where("LOWER(user_name) = LOWER(?) OR LOWER(email) = LOWER(?)", name, name)
		}
		if err := query.Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errNameTaken
		}
		if err := checkEmailAvailable(tx, email, 0); err != nil {
			return err
		}
		return tx.Create(&u).Error
	})
	return u, err
}

func (h *UserHandler) Register(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if c.ContentType() != "application/json" {
		dto.CustomResult(http.StatusUnsupportedMediaType, dto.FAILED, nil, "请输入 JSON 注册信息", c)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	ip, _ := loginLimiterKeys(c, "")
	if !reserveLoginAttempts("register|"+ip, "") {
		dto.CustomResult(http.StatusTooManyRequests, dto.FAILED, nil, "注册请求过于频繁，请稍后再试", c)
		return
	}
	var req registerRequest
	if c.ShouldBindJSON(&req) != nil {
		dto.Failed("注册信息无效", c)
		return
	}
	conn := db.Mdb.WithContext(c.Request.Context())
	settings, err := getViewerSettings(conn)
	if err != nil {
		dto.Failed("无法读取注册设置", c)
		return
	}
	if settings.RegistrationMode == registrationClosed {
		dto.Failed(errRegistrationClosed.Error(), c)
		return
	}
	smtpCfg, smtpErr := repobase.GetSMTPConfig()
	if smtpErr != nil || !smtpCfg.IsReady() {
		dto.Failed(errEmailServiceUnavailable.Error(), c)
		return
	}
	email, err := normalizeEmail(req.Email)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	if err := verifyEmailCodeNonDestructive(c.Request.Context(), email, req.EmailCode); err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	u, err := registerViewer(conn, req)
	if err != nil {
		switch err {
		case errInvalidEmail, errEmailTaken, errAccountLimit, errRegistrationClosed, errInvalidInvite, errNameTaken, errInvalidUsername, errInvalidPassword:
			dto.Failed(err.Error(), c)
		default:
			dto.Failed("暂时无法完成注册，请稍后重试", c)
		}
		return
	}
	clearEmailCode(email)
	device, err := httpx.BrowserDeviceID(c)
	if err != nil {
		dto.Success(gin.H{"signedIn": false}, "注册成功，请登录", c)
		return
	}
	token, err := UserSvc.loginOnDevice(u.UserName, req.Password, device, sessionLabel(c.Request.UserAgent(), req.ClientDevice))
	if err != nil {
		dto.Success(gin.H{"signedIn": false}, "注册成功，请登录", c)
		return
	}
	httpx.SetAuthCookie(c, token)
	httpx.SetBrowserDeviceCookie(c, device)
	dto.Success(gin.H{"signedIn": true}, "注册成功", c)
}
