package user

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"server/internal/config"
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

const subscriptionCipherPurpose = "ecohub-viewer-subscription-storage:"

func viewerSecretCipher(purpose string) (cipher.AEAD, error) {
	key := sha256.Sum256([]byte(purpose + config.JwtSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// ValidateViewerSubscription checks that a saved credential still belongs to an enabled account.
func ValidateViewerSubscription(ctx context.Context, key string) (bool, error) {
	if len(key) != 50 || !strings.HasPrefix(key, "s_") {
		return false, nil
	}
	if db.Mdb == nil {
		return false, errors.New("数据库未连接")
	}
	var row model.ViewerSubscription
	tokens, users := model.TableViewerSubscription, model.TableUser
	err := db.Mdb.WithContext(ctx).Table(tokens).
		Select(tokens+".user_id").
		Joins("JOIN "+users+" ON "+users+".id = "+tokens+".user_id").
		Where(tokens+".digest = ? AND ("+tokens+".expires_at IS NULL OR "+tokens+".expires_at > ?) AND "+users+".status = 0 AND "+users+".deleted_at IS NULL",
			tokenDigest(key), time.Now()).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func subscriptionKey(sub model.ViewerSubscription) string {
	aead, err := viewerSecretCipher(subscriptionCipherPurpose)
	if err != nil {
		return ""
	}
	raw, err := aead.Open(nil, nil, sub.EncryptedKey, []byte(sub.Digest))
	if err != nil || tokenDigest(string(raw)) != sub.Digest {
		return ""
	}
	return string(raw)
}

func managedViewer(c *gin.Context, conn *gorm.DB, lock bool) (model.User, error) {
	c.Header("Cache-Control", "private, no-store")
	claims, authenticated := httpx.CurrentClaims(c)
	id, valid := positiveID(c.Param("id"))
	if !valid || !authenticated || !model.IsAdmin(claims.UserID, claims.Role) {
		return model.User{}, errors.New("无法管理该账号")
	}
	var owner model.User
	if lock {
		conn = conn.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := conn.First(&owner, id).Error; err != nil {
		return model.User{}, errors.New("账号不存在")
	}
	if model.IsAdmin(owner.ID, owner.Role) && owner.ID != claims.UserID && claims.UserID != config.UserIdInitialVal {
		return model.User{}, errors.New("仅超级管理员可管理其他管理员")
	}
	return owner, nil
}

func (h *UserHandler) ViewerSubscription(c *gin.Context) {
	conn := db.Mdb.WithContext(c.Request.Context())
	owner, err := managedViewer(c, conn, false)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	sendSubscription(c, conn, owner)
}

func (h *UserHandler) OwnSubscription(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	conn, id, ok := libraryRequest(c)
	if !ok {
		return
	}
	site, siteErr := repobase.GetSiteBasic()
	if siteErr != nil {
		dto.Failed("无法读取订阅设置", c)
		return
	}
	if site.SubscriptionMode() != model.SubscriptionAccount {
		dto.Success(nil, "未开放", c)
		return
	}
	if c.Query("summary") == "1" {
		var sub model.ViewerSubscription
		hasSub := false
		var expiresAt *time.Time
		if err := conn.Select("user_id", "expires_at").Where("user_id = ? AND (expires_at IS NULL OR expires_at > ?)", id, time.Now()).Take(&sub).Error; err == nil {
			hasSub = true
			expiresAt = sub.ExpiresAt
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			dto.Failed("无法读取订阅", c)
			return
		}
		var reqRow model.ViewerSubscriptionRequest
		requestStatus := ""
		if err := conn.Select("status").First(&reqRow, id).Error; err == nil {
			requestStatus = reqRow.Status
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			dto.Failed("无法读取申请状态", c)
			return
		}
		dto.Success(gin.H{
			"available":       true,
			"hasSubscription": hasSub,
			"expiresAt":       expiresAt,
			"requestStatus":   requestStatus,
		}, "获取成功", c)
		return
	}
	var owner model.User
	if err := conn.Where("status = 0").First(&owner, id).Error; err != nil {
		dto.Failed("账号不可用", c)
		return
	}
	var subData any
	var sub model.ViewerSubscription
	if err := conn.First(&sub, owner.ID).Error; err == nil {
		key := subscriptionKey(sub)
		invalid := key == ""
		if sub.ExpiresAt != nil && !sub.ExpiresAt.After(time.Now()) {
			key = ""
		}
		subData = gin.H{"key": key, "requiresReissue": invalid, "expiresAt": sub.ExpiresAt, "createdAt": sub.CreatedAt}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		dto.Failed("无法读取订阅", c)
		return
	}
	var reqData any
	var reqRow model.ViewerSubscriptionRequest
	if err := conn.First(&reqRow, owner.ID).Error; err == nil {
		reqData = gin.H{
			"status":       reqRow.Status,
			"reason":       reqRow.Reason,
			"rejectReason": reqRow.RejectReason,
			"createdAt":    reqRow.CreatedAt,
			"reviewedAt":   reqRow.ReviewedAt,
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		dto.Failed("无法读取申请记录", c)
		return
	}
	dto.Success(gin.H{"subscription": subData, "request": reqData}, "获取成功", c)
}

func (h *UserHandler) RenewSubscription(c *gin.Context) {
	var req struct {
		Days           int       `json:"days"`
		Permanent      bool      `json:"permanent"`
		PreviousExpiry time.Time `json:"previousExpiry"`
	}
	if c.ShouldBindJSON(&req) != nil || (!req.Permanent && req.Days != 7 && req.Days != 30 && req.Days != 90) {
		dto.Failed("请选择续期时长", c)
		return
	}
	err := db.Mdb.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		owner, err := managedViewer(c, tx, true)
		if err != nil {
			return err
		}
		if owner.Status != 0 {
			return errors.New("账号未启用")
		}
		var sub model.ViewerSubscription
		if err := tx.First(&sub, owner.ID).Error; err != nil || sub.ExpiresAt == nil || sub.ExpiresAt.Unix() != req.PreviousExpiry.Unix() {
			return errors.New("订阅已变化，请刷新")
		}
		var expires *time.Time
		if !req.Permanent {
			start := time.Now().Truncate(time.Second)
			if sub.ExpiresAt.After(start) {
				start = *sub.ExpiresAt
			}
			end := start.AddDate(0, 0, req.Days).Truncate(time.Second)
			expires = &end
		}
		return tx.Model(&sub).Update("expires_at", expires).Error
	})
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	h.ViewerSubscription(c)
}

func sendSubscription(c *gin.Context, conn *gorm.DB, owner model.User) {
	var sub model.ViewerSubscription
	if err := conn.First(&sub, owner.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			dto.Success(nil, "获取成功", c)
		} else {
			dto.Failed("无法读取订阅", c)
		}
		return
	}
	key := subscriptionKey(sub)
	invalid := key == ""
	if owner.Status != 0 || (sub.ExpiresAt != nil && !sub.ExpiresAt.After(time.Now())) {
		key = ""
	}
	dto.Success(gin.H{"key": key, "requiresReissue": invalid, "expiresAt": sub.ExpiresAt, "createdAt": sub.CreatedAt}, "获取成功", c)
}

func createSubscriptionRecord(tx *gorm.DB, ownerID uint, expiresAt *time.Time) (model.ViewerSubscription, string, error) {
	random, err := utils.RandomString(24)
	if err != nil {
		return model.ViewerSubscription{}, "", errors.New("无法生成订阅密钥")
	}
	key := "s_" + random
	aead, err := viewerSecretCipher(subscriptionCipherPurpose)
	if err != nil {
		return model.ViewerSubscription{}, "", errors.New("无法加密订阅密钥")
	}
	digest := tokenDigest(key)
	sub := model.ViewerSubscription{
		UserID:       ownerID,
		Digest:       digest,
		EncryptedKey: aead.Seal(nil, nil, []byte(key), []byte(digest)),
		ExpiresAt:    expiresAt,
		CreatedAt:    time.Now(),
	}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"digest", "encrypted_key", "expires_at", "created_at"}),
	}).Create(&sub).Error; err != nil {
		return model.ViewerSubscription{}, "", errors.New("无法保存订阅，请重试")
	}
	return sub, key, nil
}

func (h *UserHandler) IssueViewerSubscription(c *gin.Context) {
	var req struct {
		ExpiresAt *time.Time `json:"expiresAt"`
	}
	if c.ShouldBindJSON(&req) != nil {
		dto.Failed("请选择有效的到期时间", c)
		return
	}
	if req.ExpiresAt != nil {
		expiry := req.ExpiresAt.Truncate(time.Second)
		req.ExpiresAt = &expiry
	}
	if req.ExpiresAt != nil && !req.ExpiresAt.After(time.Now()) {
		dto.Failed("请选择有效的到期时间", c)
		return
	}
	var sub model.ViewerSubscription
	var key string
	err := db.Mdb.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		owner, err := managedViewer(c, tx, true)
		if err != nil {
			return err
		}
		if owner.Status != 0 {
			return errors.New("只有已启用的账号可以创建订阅")
		}
		var createErr error
		sub, key, createErr = createSubscriptionRecord(tx, owner.ID, req.ExpiresAt)
		if createErr != nil {
			return createErr
		}
		claims, _ := httpx.CurrentClaims(c)
		now := time.Now()
		var reviewerID *uint
		if claims != nil && claims.UserID > 0 {
			rid := claims.UserID
			reviewerID = &rid
		}
		return tx.Model(&model.ViewerSubscriptionRequest{}).
			Where("user_id = ? AND status = ?", owner.ID, model.SubscriptionRequestPending).
			Updates(map[string]any{
				"status":        model.SubscriptionRequestApproved,
				"reject_reason": "",
				"reviewed_at":   &now,
				"reviewed_by":   reviewerID,
			}).Error
	})
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(gin.H{"key": key, "expiresAt": sub.ExpiresAt, "createdAt": sub.CreatedAt}, "生成成功", c)
}

func (h *UserHandler) RevokeViewerSubscription(c *gin.Context) {
	err := db.Mdb.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		owner, err := managedViewer(c, tx, true)
		if err != nil {
			return err
		}
		if err := tx.Delete(&model.ViewerSubscription{}, owner.ID).Error; err != nil {
			return errors.New("无法撤销订阅，请重试")
		}
		return nil
	})
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.SuccessOnlyMsg("订阅已撤销", c)
}
