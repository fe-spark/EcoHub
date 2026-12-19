package user

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"server/internal/httpx"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxSubscriptionReasonLen = 200

// alignedDayStart 将时间对齐到次日 00:00（本地时区），保证实际可用时长不少于所选天数。
func alignedDayStart(base time.Time, days int) time.Time {
	local := base.In(time.Local)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.Local)
	return start.AddDate(0, 0, days+1).Truncate(time.Second)
}

// computeRenewalExpiry 统一续期到期时间计算：未过期则在原到期时间上顺延（保留秒精度），否则按次日零点对齐。
func computeRenewalExpiry(existingExpiry *time.Time, days int, now time.Time) time.Time {
	if existingExpiry != nil && existingExpiry.After(now) {
		return existingExpiry.AddDate(0, 0, days).Truncate(time.Second)
	}
	return alignedDayStart(now, days)
}

func currentReviewerID(c *gin.Context) *uint {
	claims, _ := httpx.CurrentClaims(c)
	if claims != nil && claims.UserID > 0 {
		rid := claims.UserID
		return &rid
	}
	return nil
}

func approvePendingRequest(tx *gorm.DB, userID uint, reviewerID *uint) error {
	now := time.Now()
	return tx.Model(&model.ViewerSubscriptionRequest{}).
		Where("user_id = ? AND status = ?", userID, model.SubscriptionRequestPending).
		Updates(map[string]any{
			"status":        model.SubscriptionRequestApproved,
			"reject_reason": "",
			"reviewed_at":   &now,
			"reviewed_by":   reviewerID,
		}).Error
}

func validateReason(raw string, required bool, label string) (string, error) {
	reason := strings.TrimSpace(raw)
	if required && reason == "" {
		return "", errors.New("请填写" + label)
	}
	if utf8.RuneCountInString(reason) > maxSubscriptionReasonLen {
		return "", errors.New(label + "不能超过 200 字")
	}
	return reason, nil
}

// SubmitSubscriptionRequest 普通用户提交或提前续期个人订阅申请。
func (h *UserHandler) SubmitSubscriptionRequest(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	conn, id, ok := libraryRequest(c)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if c.ShouldBindJSON(&req) != nil {
		dto.Failed("请求参数无效", c)
		return
	}
	reason, err := validateReason(req.Reason, true, "申请理由")
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	site, siteErr := repobase.GetSiteBasic()
	if siteErr != nil {
		dto.Failed("无法读取订阅设置", c)
		return
	}
	if site.SubscriptionMode() != model.SubscriptionAccount {
		dto.Failed("当前未开放订阅申请", c)
		return
	}
	var row model.ViewerSubscriptionRequest
	err = conn.Transaction(func(tx *gorm.DB) error {
		var owner model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&owner, id).Error; err != nil {
			return errors.New("账号不存在")
		}
		if owner.Status != 0 {
			return errors.New("账号未启用")
		}
		var sub model.ViewerSubscription
		if err := tx.First(&sub, owner.ID).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("无法读取当前订阅")
		} else if err == nil && sub.ExpiresAt == nil {
			return errors.New("当前订阅已长期有效，无需申请")
		}
		var existing model.ViewerSubscriptionRequest
		if err := tx.First(&existing, owner.ID).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("无法读取申请记录")
		} else if err == nil && existing.Status == model.SubscriptionRequestPending {
			return errors.New("已有待审核的申请，请耐心等待")
		}
		row = model.ViewerSubscriptionRequest{
			UserID:       owner.ID,
			Reason:       reason,
			Status:       model.SubscriptionRequestPending,
			RejectReason: "",
			CreatedAt:    time.Now(),
			ReviewedAt:   nil,
			ReviewedBy:   nil,
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"reason", "status", "reject_reason", "created_at", "reviewed_at", "reviewed_by"}),
		}).Create(&row).Error
	})
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(gin.H{
		"status":       row.Status,
		"reason":       row.Reason,
		"rejectReason": row.RejectReason,
		"createdAt":    row.CreatedAt,
		"reviewedAt":   row.ReviewedAt,
	}, "申请已提交", c)
}

// SubscriptionRequests 管理员分页查看订阅申请列表。
func (h *UserHandler) SubscriptionRequests(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if db.Mdb == nil {
		dto.Failed("数据库未连接", c)
		return
	}
	conn := db.Mdb.WithContext(c.Request.Context())
	status := strings.TrimSpace(c.Query("status"))
	current, _ := strconv.Atoi(c.DefaultQuery("current", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if current < 1 {
		current = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	query := conn.Table(model.TableViewerSubscriptionRequest+" AS r").
		Joins("JOIN "+model.TableUser+" AS u ON u.id = r.user_id AND u.deleted_at IS NULL")
	switch status {
	case model.SubscriptionRequestPending, model.SubscriptionRequestApproved, model.SubscriptionRequestRejected:
		query = query.Where("r.status = ?", status)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		dto.Failed("无法读取申请列表", c)
		return
	}
	var pendingCount int64
	if err := conn.Table(model.TableViewerSubscriptionRequest+" AS r").
		Joins("JOIN "+model.TableUser+" AS u ON u.id = r.user_id AND u.deleted_at IS NULL").
		Where("r.status = ?", model.SubscriptionRequestPending).
		Count(&pendingCount).Error; err != nil {
		dto.Failed("无法统计待审核数量", c)
		return
	}

	type requestRow struct {
		UserID       uint       `json:"userId"`
		UserName     string     `json:"userName"`
		NickName     string     `json:"nickName"`
		Email        string     `json:"email"`
		UserStatus   int        `json:"userStatus"`
		Reason       string     `json:"reason"`
		Status       string     `json:"status"`
		RejectReason string     `json:"rejectReason"`
		CreatedAt    time.Time  `json:"createdAt"`
		ReviewedAt   *time.Time `json:"reviewedAt"`
		ExpiresAt    *time.Time `json:"expiresAt"`
		HasSub       bool       `json:"hasSubscription"`
	}
	var rows []requestRow
	if err := query.
		Select("r.user_id, u.user_name, u.nick_name, u.email, u.status AS user_status, r.reason, r.status, r.reject_reason, r.created_at, r.reviewed_at, s.expires_at, CASE WHEN s.user_id IS NOT NULL THEN 1 ELSE 0 END AS has_sub").
		Joins("LEFT JOIN " + model.TableViewerSubscription + " AS s ON s.user_id = r.user_id").
		Order("CASE WHEN r.status = 'pending' THEN 0 ELSE 1 END, r.created_at DESC").
		Offset((current - 1) * pageSize).
		Limit(pageSize).
		Scan(&rows).Error; err != nil {
		dto.Failed("无法读取申请列表", c)
		return
	}
	if rows == nil {
		rows = []requestRow{}
	}
	dto.Success(gin.H{
		"list":         rows,
		"total":        total,
		"pendingCount": pendingCount,
	}, "获取成功", c)
}

// ReviewSubscriptionRequest 管理员审批订阅申请（通过时可选择时长或长期；已有未过期订阅则沿用原密钥顺延）。
func (h *UserHandler) ReviewSubscriptionRequest(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	var req struct {
		Action       string `json:"action"`
		Days         int    `json:"days"`
		Permanent    bool   `json:"permanent"`
		RejectReason string `json:"rejectReason"`
	}
	if c.ShouldBindJSON(&req) != nil {
		dto.Failed("请求参数无效", c)
		return
	}
	action := strings.TrimSpace(req.Action)
	if action != "approve" && action != "reject" {
		dto.Failed("无效的审批操作", c)
		return
	}
	if action == "approve" && !req.Permanent && req.Days != 7 && req.Days != 30 && req.Days != 90 {
		dto.Failed("请选择有效的订阅时长", c)
		return
	}
	rejectReason := ""
	if action == "reject" {
		var err error
		rejectReason, err = validateReason(req.RejectReason, false, "拒绝原因")
		if err != nil {
			dto.Failed(err.Error(), c)
			return
		}
	}
	reviewerID := currentReviewerID(c)
	now := time.Now()
	err := db.Mdb.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		owner, err := managedViewer(c, tx, true)
		if err != nil {
			return err
		}
		var reqRow model.ViewerSubscriptionRequest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&reqRow, owner.ID).Error; err != nil {
			return errors.New("申请记录不存在")
		}
		if reqRow.Status != model.SubscriptionRequestPending {
			return errors.New("该申请已处理")
		}
		if action == "reject" {
			return tx.Model(&reqRow).Updates(map[string]any{
				"status":        model.SubscriptionRequestRejected,
				"reject_reason": rejectReason,
				"reviewed_at":   &now,
				"reviewed_by":   reviewerID,
			}).Error
		}
		if owner.Status != 0 {
			return errors.New("账号已停用，无法通过申请")
		}
		var existing model.ViewerSubscription
		subErr := tx.First(&existing, owner.ID).Error
		if subErr != nil && !errors.Is(subErr, gorm.ErrRecordNotFound) {
			return errors.New("无法读取当前订阅")
		}
		hasSub := subErr == nil
		hasActive := hasSub && (existing.ExpiresAt == nil || existing.ExpiresAt.After(now))
		if hasActive && existing.ExpiresAt == nil {
			return errors.New("当前订阅已长期有效，无需续期")
		}
		var targetExpiry *time.Time
		if !req.Permanent {
			t := computeRenewalExpiry(existing.ExpiresAt, req.Days, now)
			targetExpiry = &t
		}
		if hasActive && subscriptionKey(existing) != "" {
			if err := tx.Model(&existing).Update("expires_at", targetExpiry).Error; err != nil {
				return errors.New("无法更新订阅期限")
			}
		} else {
			if _, _, err := createSubscriptionRecord(tx, owner.ID, targetExpiry); err != nil {
				return err
			}
		}
		return tx.Model(&reqRow).Updates(map[string]any{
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
	if action == "approve" {
		dto.SuccessOnlyMsg("已通过并签发订阅", c)
		return
	}
	dto.SuccessOnlyMsg("已拒绝该申请", c)
}
