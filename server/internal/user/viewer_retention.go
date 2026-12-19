package user

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type retentionPolicy struct {
	HistoryLimit     int  `json:"historyLimit"`
	HistoryDays      int  `json:"historyDays"`
	FavoriteLimit    int  `json:"favoriteLimit"`
	AccountLimit     int  `json:"accountLimit"`
	PendingDays      int  `json:"pendingDays"`
	RejectedDays     int  `json:"rejectedDays"`
	InviteDays       int  `json:"inviteDays"`
	SubscriptionDays int  `json:"subscriptionDays"`
	Automatic        bool `json:"automatic"`
}

func policyFor(settings model.ViewerSettings) (retentionPolicy, error) {
	p := retentionPolicy{
		HistoryLimit: 500, HistoryDays: 180, FavoriteLimit: 1000, AccountLimit: 500,
		PendingDays: 15, RejectedDays: 30, InviteDays: 30, SubscriptionDays: 30, Automatic: true,
	}
	if settings.Retention != "" {
		if err := json.Unmarshal([]byte(settings.Retention), &p); err != nil {
			return p, err
		}
	}
	return p, nil
}

// SeedRetentionDefaults runs only on fresh installs and explicit resets.
// An upgraded site keeps its previous policy until the administrator confirms it.
func SeedRetentionDefaults() error {
	settings := model.ViewerSettings{ID: 1, RegistrationMode: registrationClosed}
	p, err := policyFor(settings)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	settings.Retention = string(raw)
	return db.Mdb.Clauses(clause.OnConflict{DoNothing: true}).Create(&settings).Error
}

var errAccountLimit = errors.New("本站账号数量已达上限，请联系管理员")

func checkAccountLimit(tx *gorm.DB, settings model.ViewerSettings) error {
	p, err := policyFor(settings)
	if err != nil || p.AccountLimit == 0 {
		return err
	}
	var count int64
	if err := tx.Model(&model.User{}).Where("id <> ? AND status NOT IN ?", config.UserIdInitialVal, []int{model.UserStatusPendingApproval, model.UserStatusRegistrationRejected}).Count(&count).Error; err != nil {
		return err
	}
	if count >= int64(p.AccountLimit) {
		return errAccountLimit
	}
	return nil
}

func (h *UserHandler) Retention(c *gin.Context) {
	settings, err := getViewerSettings(db.Mdb.WithContext(c.Request.Context()))
	p, parseErr := policyFor(settings)
	if err != nil || parseErr != nil {
		dto.Failed("读取保留策略失败", c)
		return
	}
	dto.Success(gin.H{"policy": p, "configured": settings.Retention != ""}, "获取成功", c)
}

var cleanupLock sync.Mutex

func (h *UserHandler) SaveRetention(c *gin.Context) {
	// Require all fields, including explicit zeroes, to avoid silently disabling a limit.
	var fields map[string]json.RawMessage
	var p retentionPolicy
	if c.ShouldBindJSON(&fields) != nil {
		dto.Failed("设置无效", c)
		return
	}
	for name, dest := range map[string]*int{
		"historyLimit":     &p.HistoryLimit,
		"historyDays":      &p.HistoryDays,
		"favoriteLimit":    &p.FavoriteLimit,
		"accountLimit":     &p.AccountLimit,
		"pendingDays":      &p.PendingDays,
		"rejectedDays":     &p.RejectedDays,
		"inviteDays":       &p.InviteDays,
		"subscriptionDays": &p.SubscriptionDays,
	} {
		raw := fields[name]
		if string(raw) == "null" || json.Unmarshal(raw, dest) != nil || *dest < 0 || *dest > 1000000 || (strings.HasSuffix(name, "Days") && *dest > 36500) {
			dto.Failed("数量最多 1000000，天数最多 36500，请输入非负整数", c)
			return
		}
	}
	if string(fields["automatic"]) == "null" || json.Unmarshal(fields["automatic"], &p.Automatic) != nil {
		dto.Failed("请指定清理方式", c)
		return
	}
	if !cleanupLock.TryLock() {
		dto.Failed("正在清理，请稍后保存", c)
		return
	}
	defer cleanupLock.Unlock()
	data, _ := json.Marshal(p)
	err := withViewerLock(db.Mdb.WithContext(c.Request.Context()), "cleanup", 0, func(conn *gorm.DB) error {
		return conn.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"retention"})}).Create(&model.ViewerSettings{ID: 1, RegistrationMode: registrationClosed, Retention: string(data)}).Error
	})
	if err != nil {
		dto.Failed("保存失败", c)
		return
	}
	dto.SuccessOnlyMsg("已保存", c)
}

const cleanupBatch = 200

type cleanupResult struct {
	History       int64 `json:"history"`
	Pending       int64 `json:"pending"`
	Rejected      int64 `json:"rejected"`
	Invites       int64 `json:"invites"`
	Subscriptions int64 `json:"subscriptions"`
}

// Recheck eligibility at delete time so renewed links and approved applications survive.
func deleteBatches(q *gorm.DB, key string, target any, count *int64) error {
	for {
		var ids []uint
		if err := q.Session(&gorm.Session{}).Model(target).Order(key).Limit(cleanupBatch).Pluck(key, &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		res := q.Session(&gorm.Session{}).Unscoped().Where(key+" IN ?", ids).Delete(target)
		if res.Error != nil {
			return res.Error
		}
		*count += res.RowsAffected
		if len(ids) < cleanupBatch {
			return nil
		}
	}
}

func trimHistory(tx *gorm.DB, uid uint, limit int, cutoff time.Time) (int64, error) {
	if limit == 0 && cutoff.IsZero() {
		return 0, nil
	}
	q := tx.Model(&model.WatchProgress{}).Where("user_id = ?", uid)
	if !cutoff.IsZero() {
		q = q.Where("updated_at < ?", cutoff)
	}
	var rows []model.WatchProgress
	// Snapshot without locking the retained prefix. A concurrent save changes revision.
	if err := q.Select("mid, revision").Order("updated_at DESC, mid DESC").Offset(limit).Limit(cleanupBatch).Find(&rows).Error; err != nil || len(rows) == 0 {
		return 0, err
	}
	return deleteUnchangedHistory(tx, uid, rows)
}

func deleteUnchangedHistory(tx *gorm.DB, uid uint, rows []model.WatchProgress) (int64, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	pairs := make([][]any, 0, len(rows))
	for _, row := range rows {
		pairs = append(pairs, []any{row.Mid, row.Revision})
	}
	// Drive the delete by (user_id, mid), even when MySQL prefers the recency index.
	if tx.Dialector.Name() == "mysql" {
		ids := make([]int64, len(rows))
		for i, row := range rows {
			ids[i] = row.Mid
		}
		r := tx.Exec("DELETE h FROM "+model.TableWatchProgress+" AS h FORCE INDEX (PRIMARY) WHERE h.user_id = ? AND h.mid IN ? AND (h.mid,h.revision) IN ?", uid, ids, pairs)
		return r.RowsAffected, r.Error
	}
	r := tx.Where("user_id = ? AND (mid, revision) IN ?", uid, pairs).Delete(&model.WatchProgress{})
	return r.RowsAffected, r.Error
}

func cleanHistory(conn *gorm.DB, p retentionPolicy, now time.Time, result *cleanupResult) error {
	if p.HistoryLimit == 0 && p.HistoryDays == 0 {
		return nil
	}
	// Skip accounts within both limits. Only candidates need a write transaction.
	var firstErr error
	var after uint
	var cutoff time.Time
	if p.HistoryDays > 0 {
		cutoff = now.AddDate(0, 0, -p.HistoryDays)
	}
	for {
		var users []uint
		q := conn.Model(&model.WatchProgress{}).Where("user_id > ?", after).Group("user_id")
		switch {
		case cutoff.IsZero():
			q = q.Having("COUNT(*) > ?", p.HistoryLimit)
		case p.HistoryLimit == 0:
			q = q.Where("updated_at < ?", cutoff)
		default:
			q = q.Having("COUNT(*) > ? OR MIN(updated_at) < ?", p.HistoryLimit, cutoff)
		}
		if err := q.Order("user_id").Limit(cleanupBatch).Pluck("user_id", &users).Error; err != nil {
			return err
		}
		for _, uid := range users {
			after = uid
			var err error
			if !cutoff.IsZero() {
				err = trimBatches(conn, uid, 0, cutoff, result)
			}
			if err == nil && p.HistoryLimit > 0 {
				err = trimBatches(conn, uid, p.HistoryLimit, time.Time{}, result)
			}
			if err != nil {
				if conn.Statement.Context.Err() != nil {
					return err
				}
				log.Printf("[Viewer] 历史清理跳过用户 %d: %v", uid, err)
				if firstErr == nil {
					firstErr = err
				}
			}
		}
		if len(users) < cleanupBatch {
			return firstErr
		}
	}
}

func trimBatches(conn *gorm.DB, uid uint, limit int, cutoff time.Time, result *cleanupResult) error {
	for {
		var n int64
		err := conn.Transaction(func(tx *gorm.DB) error {
			var err error
			n, err = trimHistory(tx, uid, limit, cutoff)
			return err
		})
		if err != nil {
			return err
		}
		result.History += n
		if n < cleanupBatch {
			return nil
		}
	}
}

func runCleanup(conn *gorm.DB, now time.Time, manual bool, expected string) (cleanupResult, error) {
	var result cleanupResult
	if !cleanupLock.TryLock() {
		return result, errors.New("清理任务已在运行")
	}
	defer cleanupLock.Unlock()
	long, closeSession := db.OpenLongSession(conn)
	defer closeSession()
	err := withViewerLock(long.WithContext(conn.Statement.Context), "cleanup", 0, func(c *gorm.DB) error {
		var e error
		result, e = cleanupLocked(c, now, manual, expected)
		return e
	})
	return result, err
}
func cleanupLocked(conn *gorm.DB, now time.Time, manual bool, expected string) (cleanupResult, error) {
	var result cleanupResult
	settings, err := getViewerSettings(conn)
	if err != nil {
		return result, err
	}
	p, err := policyFor(settings)
	if err != nil {
		return result, err
	}
	if manual && (expected == "" || expected != settings.Retention) {
		return result, errors.New("请刷新并确认已保存的策略")
	}
	if !manual && !p.Automatic {
		return result, nil
	}
	// Before first confirmation preserve the previous two cleanup rules only.
	if settings.Retention == "" {
		p.HistoryDays = 0
		p.HistoryLimit = 0
		p.PendingDays = 0
		p.SubscriptionDays = 0
	}
	for _, job := range []struct {
		days, status int
		count        *int64
	}{{p.PendingDays, model.UserStatusPendingApproval, &result.Pending}, {p.RejectedDays, model.UserStatusRegistrationRejected, &result.Rejected}} {
		if job.days == 0 {
			continue
		}
		q := conn.Where("id <> ? AND status = ? AND role = ? AND registration_source = ? AND updated_at < ? AND deleted_at IS NULL", config.UserIdInitialVal, job.status, model.UserRoleViewer, model.RegistrationSourceApproval, now.AddDate(0, 0, -job.days))
		if err := deleteBatches(q, "id", &model.User{}, job.count); err != nil {
			return result, err
		}
	}
	if p.SubscriptionDays > 0 {
		if err := deleteBatches(conn.Where("expires_at < ?", now.AddDate(0, 0, -p.SubscriptionDays)), "user_id", &model.ViewerSubscription{}, &result.Subscriptions); err != nil {
			return result, err
		}
	}
	if p.InviteDays > 0 {
		if err := cleanInvites(conn, now, p.InviteDays, &result.Invites); err != nil {
			return result, err
		}
	}
	err = cleanHistory(conn, p, now, &result)
	return result, err
}

func (h *UserHandler) Cleanup(c *gin.Context) {
	var p retentionPolicy
	if c.ShouldBindJSON(&p) != nil {
		dto.Failed("请确认策略", c)
		return
	}
	expected, _ := json.Marshal(p)
	result, err := runCleanup(db.Mdb.WithContext(c.Request.Context()), time.Now(), true, string(expected))
	if err != nil {
		log.Printf("[Viewer] 清理失败: %v", err)
		dto.Failed("清理未完成，请刷新策略后重试，已完成的批次不会回滚", c)
		return
	}
	dto.Success(result, "清理完成", c)
}

func RunViewerCleanup(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		if conn := db.Mdb; conn != nil {
			if _, err := runCleanup(conn.WithContext(ctx), time.Now(), false, ""); err != nil && ctx.Err() == nil {
				log.Printf("[Viewer] 清理失败: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
