package user

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"server/internal/httpx"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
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
	UserName   string `json:"userName"`
	Password   string `json:"password"`
	InviteCode string `json:"inviteCode"`
}

var (
	errRegistrationClosed = errors.New("站点暂未开放注册")
	errInvalidInvite      = errors.New("邀请码无效、已过期或已用完")
	errNameTaken          = errors.New("用户名已被使用")
	errInvalidUsername    = errors.New("用户名须为 3 至 32 个字符，仅支持文字、数字、下划线和连字符")
	errInvalidPassword    = errors.New("密码至少 8 个字符，最多 128 字节")
)

func lockViewerSettings(tx *gorm.DB) (model.ViewerSettings, error) {
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.ViewerSettings{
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
	if utf8.RuneCountInString(req.Password) < 8 || len(req.Password) > 128 || strings.TrimSpace(req.Password) == "" {
		return model.User{}, errInvalidPassword
	}
	settings, err := getViewerSettings(conn)
	if err != nil {
		return model.User{}, err
	}
	if settings.RegistrationMode == registrationClosed {
		return model.User{}, errRegistrationClosed
	}
	salt, err := utils.GenerateSalt()
	if err != nil {
		return model.User{}, err
	}
	hash := utils.PasswordEncrypt(req.Password, salt)
	if hash == "" {
		return model.User{}, errors.New("无法生成密码哈希")
	}
	u := model.User{UserName: name, NickName: name, Role: model.UserRoleViewer, Salt: salt, Password: hash}
	err = conn.Transaction(func(tx *gorm.DB) error {
		current, err := lockViewerSettings(tx)
		if err != nil {
			return err
		}
		if current.RegistrationMode == registrationClosed {
			return errRegistrationClosed
		}
		var count int64
		if err := tx.Model(&model.User{}).Where("user_name = ? OR email = ?", name, name).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errNameTaken
		}
		if current.RegistrationMode == registrationInvite {
			var invite model.ViewerInvite
			digest := tokenDigest(strings.TrimSpace(req.InviteCode))
			if err := tx.Where("digest = ?", digest).First(&invite).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return errInvalidInvite
				}
				return err
			}
			result := tx.Model(&model.ViewerInvite{}).
				Where("id = ? AND revoked = ? AND uses < max_uses AND (expires_at IS NULL OR expires_at > ?)", invite.ID, false, time.Now()).
				UpdateColumn("uses", gorm.Expr("uses + 1"))
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errInvalidInvite
			}
			u.InviteID = &invite.ID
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
	u, err := registerViewer(db.Mdb.WithContext(c.Request.Context()), req)
	if err != nil {
		switch err {
		case errRegistrationClosed, errInvalidInvite, errNameTaken, errInvalidUsername, errInvalidPassword:
			dto.Failed(err.Error(), c)
		default:
			dto.Failed("暂时无法完成注册，请稍后重试", c)
		}
		return
	}
	token, err := UserSvc.UserLogin(u.UserName, req.Password)
	if err != nil {
		dto.Success(gin.H{"signedIn": false}, "注册成功，请登录", c)
		return
	}
	httpx.SetAuthCookie(c, token)
	dto.Success(gin.H{"signedIn": true}, "注册成功", c)
}

func (h *UserHandler) RegistrationMode(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	h.ViewerSettings(c)
}

func (h *UserHandler) ViewerSettings(c *gin.Context) {
	settings, err := getViewerSettings(db.Mdb.WithContext(c.Request.Context()))
	if err != nil {
		dto.Failed("无法读取注册设置", c)
		return
	}
	dto.Success(settings, "获取成功", c)
}

func (h *UserHandler) SaveViewerSettings(c *gin.Context) {
	var req model.ViewerSettings
	if c.ShouldBindJSON(&req) != nil || (req.RegistrationMode != registrationClosed && req.RegistrationMode != registrationPublic && req.RegistrationMode != registrationInvite) {
		dto.Failed("注册模式无效", c)
		return
	}
	req.ID = 1
	if err := db.Mdb.WithContext(c.Request.Context()).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"registration_mode"}),
	}).Create(&req).Error; err != nil {
		dto.Failed("无法保存注册设置", c)
		return
	}
	dto.SuccessOnlyMsg("已保存", c)
}

func (h *UserHandler) ViewerInvites(c *gin.Context) {
	var list []model.ViewerInvite
	page := dto.GetPageParams(c)
	size := min(100, max(1, page.PageSize))
	conn := db.Mdb.WithContext(c.Request.Context())
	var total int64
	if err := conn.Model(&model.ViewerInvite{}).Count(&total).Error; err != nil {
		dto.Failed("无法读取邀请码", c)
		return
	}
	if err := conn.Order("id DESC").Offset((min(1000000, max(1, page.Current)) - 1) * size).Limit(size).Find(&list).Error; err != nil {
		dto.Failed("无法读取邀请码", c)
		return
	}
	dto.Success(gin.H{"list": list, "total": total}, "获取成功", c)
}

func (h *UserHandler) CreateViewerInvites(c *gin.Context) {
	var req struct {
		Count     int        `json:"count"`
		MaxUses   int        `json:"maxUses"`
		ExpiresAt *time.Time `json:"expiresAt"`
	}
	if c.ShouldBindJSON(&req) != nil || req.Count < 1 || req.Count > 50 || req.MaxUses < 1 || req.MaxUses > 1000 ||
		(req.ExpiresAt != nil && !req.ExpiresAt.After(time.Now())) {
		dto.Failed("数量、使用次数或有效期无效", c)
		return
	}
	type result struct {
		model.ViewerInvite
		Code string `json:"code"`
	}
	invites := make([]model.ViewerInvite, 0, req.Count)
	codes := make([]string, 0, req.Count)
	for range req.Count {
		code, err := utils.RandomString(24)
		if err != nil {
			dto.Failed("无法生成邀请码", c)
			return
		}
		codes = append(codes, code)
		invites = append(invites, model.ViewerInvite{Digest: tokenDigest(code), MaxUses: req.MaxUses, ExpiresAt: req.ExpiresAt})
	}
	if err := db.Mdb.WithContext(c.Request.Context()).Create(&invites).Error; err != nil {
		dto.Failed("无法保存邀请码", c)
		return
	}
	out := make([]result, 0, len(invites))
	for i, invite := range invites {
		out = append(out, result{ViewerInvite: invite, Code: codes[i]})
	}
	c.Header("Cache-Control", "no-store")
	dto.Success(out, "生成成功", c)
}

func (h *UserHandler) RevokeViewerInvite(c *gin.Context) {
	id, ok := positiveID(c.Param("id"))
	if !ok {
		dto.Failed("邀请码编号无效", c)
		return
	}
	if err := db.Mdb.WithContext(c.Request.Context()).Model(&model.ViewerInvite{}).Where("id = ?", id).UpdateColumn("revoked", true).Error; err != nil {
		dto.Failed("无法撤销邀请码", c)
		return
	}
	dto.SuccessOnlyMsg("已撤销", c)
}
