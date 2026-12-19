package user

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestBuildSubscriptionApprovedMail(t *testing.T) {
	expiry := time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local)
	subject, body := buildSubscriptionApprovedMail("示例站点", "https://media.example.com", "张三", false, &expiry)
	if subject != "[示例站点] 订阅申请已通过" {
		t.Fatalf("unexpected subject: %q", subject)
	}
	for _, want := range []string{"张三", "订阅申请已通过并签发", "2026-12-31 00:00", "我的订阅", "TVBox", "https://media.example.com", "请勿转发"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q: %s", want, body)
		}
	}

	renewSub, renewBody := buildSubscriptionApprovedMail("", "", "", true, nil)
	if renewSub != "[EcoHub] 订阅续期已通过" {
		t.Fatalf("unexpected renew subject: %q", renewSub)
	}
	if !strings.Contains(renewBody, "长期有效") || !strings.Contains(renewBody, "订阅续期申请已通过") {
		t.Fatalf("unexpected renew body: %s", renewBody)
	}
}

func TestReviewSubscriptionRequest_SendsApprovalEmail(t *testing.T) {
	origDB, origRdb := db.Mdb, db.Rdb
	origSend := sendSubscriptionApprovedMailFn
	conn, rClient := setupUserServiceTestDB(t)
	t.Cleanup(func() {
		sendSubscriptionApprovedMailFn = origSend
		_ = db.Rdb.Close()
		rClient.Close()
		db.Mdb, db.Rdb = origDB, origRdb
	})
	if err := conn.AutoMigrate(&model.SMTPConfigRecord{}, &model.SiteConfigRecord{}, &model.ViewerSubscription{}, &model.ViewerSubscriptionRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := repobase.SaveSiteBasic(model.BasicConfig{
		SiteName: "EcoHub 测试站",
		SiteURL:  "https://eco.example.test",
	}); err != nil {
		t.Fatal(err)
	}

	admin := model.User{Model: gorm.Model{ID: config.UserIdInitialVal}, UserName: "root", Role: model.UserRoleAdmin, Status: 0}
	viewerWithEmail := model.User{Model: gorm.Model{ID: 301}, UserName: "alice", NickName: "Alice", Email: "alice@example.test", Role: model.UserRoleViewer, Status: 0}
	viewerNoEmail := model.User{Model: gorm.Model{ID: 302}, UserName: "bob", Email: "", Role: model.UserRoleViewer, Status: 0}
	for _, u := range []model.User{admin, viewerWithEmail, viewerNoEmail} {
		if err := conn.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, uid := range []uint{301, 302} {
		if err := conn.Create(&model.ViewerSubscriptionRequest{
			UserID:    uid,
			Reason:    "客厅电视 TVBox",
			Status:    model.SubscriptionRequestPending,
			CreatedAt: time.Now(),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/manage/viewer/subscription-requests/:id/review", func(c *gin.Context) {
		c.Set(config.AuthUserClaims, &utils.UserClaims{UserID: admin.ID, UserName: admin.UserName, Role: admin.Role})
		UserHd.ReviewSubscriptionRequest(c)
	})

	doReview := func(ctx context.Context, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	type sentMail struct {
		to, subject, body string
		ctxErr            error
	}
	sentCh := make(chan sentMail, 2)
	sendSubscriptionApprovedMailFn = func(ctx context.Context, _ model.SMTPConfig, to, subject, body string) error {
		sentCh <- sentMail{to: to, subject: subject, body: body, ctxErr: ctx.Err()}
		return errors.New("mock smtp error should not break approval")
	}

	// 1. SMTP 未启用时仍可正常审批通过，且不触发发信
	if err := repobase.SaveSMTPConfig(model.SMTPConfig{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if w := doReview(t.Context(), "/api/manage/viewer/subscription-requests/302/review", `{"action":"approve","days":30}`); !bytes.Contains(w.Body.Bytes(), []byte(`"code":0`)) {
		t.Fatalf("expected approve without SMTP succeed, got %s", w.Body.String())
	}

	// 2. 开启 SMTP 后审批通过有邮箱的用户：应异步发送不含密钥的通知邮件，且不随请求 ctx 取消
	if err := repobase.SaveSMTPConfig(model.SMTPConfig{
		Enabled:   true,
		Host:      "smtp.example.com",
		Port:      465,
		Security:  model.SMTPSecurityTLS,
		FromEmail: "noreply@example.com",
	}); err != nil {
		t.Fatal(err)
	}
	reqCtx, cancel := context.WithCancel(t.Context())
	w := doReview(reqCtx, "/api/manage/viewer/subscription-requests/301/review", `{"action":"approve","days":30}`)
	cancel()
	if !bytes.Contains(w.Body.Bytes(), []byte(`"code":0`)) {
		t.Fatalf("expected approve succeed even if mail fails asynchronously, got %s", w.Body.String())
	}

	select {
	case mail := <-sentCh:
		if mail.to != "alice@example.test" {
			t.Fatalf("unexpected recipient: %q", mail.to)
		}
		if mail.ctxErr != nil {
			t.Fatalf("expected independent send context, got err=%v", mail.ctxErr)
		}
		if !strings.Contains(mail.subject, "订阅申请已通过") || !strings.Contains(mail.body, "https://eco.example.test") {
			t.Fatalf("unexpected mail content: subject=%q body=%q", mail.subject, mail.body)
		}
		var sub model.ViewerSubscription
		if err := conn.First(&sub, 301).Error; err == nil {
			if key := subscriptionKey(sub); key != "" && strings.Contains(mail.body, key) {
				t.Fatal("notification email must not leak plaintext subscription key")
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for approval notification email")
	}

	// 3. 确认仅发出一封（无邮箱用户未触发发信）
	select {
	case extra := <-sentCh:
		t.Fatalf("unexpected extra email sent: %+v", extra)
	case <-time.After(100 * time.Millisecond):
	}
}
