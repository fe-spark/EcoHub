package user

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"server/internal/httpx"
	"server/internal/infra/db"
	"server/internal/mailer"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxSubscriptionReasonLen      = 200
	subscriptionNotifySendTimeout = 15 * time.Second
)

var sendSubscriptionApprovedMailFn = mailer.Send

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

func formatSubscriptionExpiry(expiry *time.Time) string {
	if expiry == nil {
		return "长期有效"
	}
	return expiry.In(time.Local).Format("2006-01-02 15:04")
}

// buildSubscriptionApprovedMail 组装审批通过通知邮件（不含订阅密钥，引导用户登录后自行获取）。
func buildSubscriptionApprovedMail(siteName, siteURL, displayName string, renewed bool, expiry *time.Time) (subject, body string) {
	siteName = strings.TrimSpace(siteName)
	if siteName == "" {
		siteName = "EcoHub"
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = "用户"
	}
	actionText := "订阅申请已通过并签发"
	subject = fmt.Sprintf("[%s] 订阅申请已通过", siteName)
	if renewed {
		actionText = "订阅续期申请已通过"
		subject = fmt.Sprintf("[%s] 订阅续期已通过", siteName)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s，您好：\r\n\r\n您在 %s 提交的%s。\r\n", displayName, siteName, actionText)
	fmt.Fprintf(&b, "有效期至：%s\r\n\r\n", formatSubscriptionExpiry(expiry))
	b.WriteString("请登录站点后，打开右上角头像菜单 →「我的订阅」，复制 TVBox、MacCMS 或直播源专属地址（或扫码导入）即可在第三方播放器中使用。\r\n")
	if url := strings.TrimSpace(siteURL); url != "" {
		fmt.Fprintf(&b, "站点地址：%s\r\n", url)
	}
	b.WriteString("\r\n安全提示：订阅链接为个人账号专属凭证，请勿转发或公开分享。\r\n")
	return subject, b.String()
}

// notifySubscriptionApproved 在事务提交后异步发送通知邮件；未配置 SMTP 或账号无邮箱时静默跳过。
func notifySubscriptionApproved(owner model.User, renewed bool, expiry *time.Time) {
	rawEmail := strings.TrimSpace(owner.Email)
	if rawEmail == "" {
		return
	}
	to, err := normalizeEmail(rawEmail)
	if err != nil {
		log.Printf("[Subscription] 跳过通知邮件：邮箱格式无效 userId=%d", owner.ID)
		return
	}
	smtpCfg, err := repobase.GetSMTPConfig()
	if err != nil || !smtpCfg.IsReady() {
		return
	}
	siteName, siteURL := "EcoHub", ""
	if basic, basicErr := repobase.GetSiteBasic(); basicErr == nil {
		if n := strings.TrimSpace(basic.SiteName); n != "" {
			siteName = n
		}
		siteURL = strings.TrimSpace(basic.SiteURL)
	}
	displayName := strings.TrimSpace(owner.NickName)
	if displayName == "" {
		displayName = owner.UserName
	}
	var expiryCopy *time.Time
	if expiry != nil {
		t := *expiry
		expiryCopy = &t
	}
	subject, body := buildSubscriptionApprovedMail(siteName, siteURL, displayName, renewed, expiryCopy)
	mailFn := sendSubscriptionApprovedMailFn
	userID := owner.ID

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[Subscription] 通知邮件发送异常 userId=%d panic=%v", userID, r)
			}
		}()
		sendCtx, cancel := context.WithTimeout(context.Background(), subscriptionNotifySendTimeout)
		defer cancel()
		if sendErr := mailFn(sendCtx, smtpCfg, to, subject, body); sendErr != nil {
			log.Printf("[Subscription] 通知邮件发送失败 userId=%d err=%v", userID, sendErr)
		}
	}()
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
	var approvedOwner model.User
	var approvedExpiry *time.Time
	var approvedRenewed bool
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
		renewed := hasActive && subscriptionKey(existing) != ""
		if renewed {
			if err := tx.Model(&existing).Update("expires_at", targetExpiry).Error; err != nil {
				return errors.New("无法更新订阅期限")
			}
		} else {
			if _, _, err := createSubscriptionRecord(tx, owner.ID, targetExpiry); err != nil {
				return err
			}
		}
		if err := tx.Model(&reqRow).Updates(map[string]any{
			"status":        model.SubscriptionRequestApproved,
			"reject_reason": "",
			"reviewed_at":   &now,
			"reviewed_by":   reviewerID,
		}).Error; err != nil {
			return err
		}
		approvedOwner = owner
		approvedExpiry = targetExpiry
		approvedRenewed = renewed
		return nil
	})
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	if action == "approve" {
		notifySubscriptionApproved(approvedOwner, approvedRenewed, approvedExpiry)
		dto.SuccessOnlyMsg("已通过并签发订阅", c)
		return
	}
	dto.SuccessOnlyMsg("已拒绝该申请", c)
}
