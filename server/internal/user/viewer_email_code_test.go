package user

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/repobase"

	"github.com/gin-gonic/gin"
)

func TestEmailCode_SendVerifyAndRollback(t *testing.T) {
	origDB, origRdb := db.Mdb, db.Rdb
	origSend := sendVerificationMailFn
	conn, rClient := setupUserServiceTestDB(t)
	t.Cleanup(func() {
		rClient.Close()
		db.Mdb, db.Rdb = origDB, origRdb
		sendVerificationMailFn = origSend
	})
	if err := conn.AutoMigrate(&model.SMTPConfigRecord{}, &model.ViewerSettings{}, &model.ViewerInvite{}); err != nil {
		t.Fatal(err)
	}
	if err := conn.Create(&model.ViewerSettings{ID: 1, RegistrationMode: registrationPublic}).Error; err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/register/email-code", UserHd.SendRegisterEmailCode)

	doSend := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/register/email-code", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1. SMTP 未配置时拒绝发送
	if w := doSend(`{"email":"new@example.com"}`); !bytes.Contains(w.Body.Bytes(), []byte("邮件服务未配置")) {
		t.Fatalf("expected fail-closed when SMTP not ready, got %s", w.Body.String())
	}

	// 开启 SMTP
	if err := repobase.SaveSMTPConfig(model.SMTPConfig{
		Enabled:   true,
		Host:      "smtp.example.com",
		Port:      465,
		Security:  model.SMTPSecurityTLS,
		FromEmail: "noreply@example.com",
	}); err != nil {
		t.Fatal(err)
	}

	// 2. 发信失败应回滚冷却与邮箱日配额，允许立即重试
	sendVerificationMailFn = func(_ context.Context, _ model.SMTPConfig, _, _, _ string) error {
		return errors.New("smtp down")
	}
	if w := doSend(`{"email":"new@example.com"}`); bytes.Contains(w.Body.Bytes(), []byte(`"code":0`)) {
		t.Fatalf("expected failure when mailer returns error, got %s", w.Body.String())
	}
	if dayVal, err := rClient.Get(emailDailyKeyPrefix + "new@example.com"); err != nil || dayVal != "0" {
		t.Fatalf("expected day count rolled back to 0 after send failure, got %q err=%v", dayVal, err)
	}
	if ttl := rClient.TTL(emailDailyKeyPrefix + "new@example.com"); ttl <= 0 {
		t.Fatalf("expected dayKey to have positive TTL, got %v", ttl)
	}

	var sentCode string
	sendVerificationMailFn = func(_ context.Context, _ model.SMTPConfig, _, _, code string) error {
		sentCode = code
		return nil
	}
	w := doSend(`{"email":"new@example.com"}`)
	var resp struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Code != 0 || !isSixDigitCode(sentCode) {
		t.Fatalf("expected retry to succeed with 6-digit code, got body=%s code=%q", w.Body.String(), sentCode)
	}

	// 3. 冷却期内重复发送被拒绝
	if w2 := doSend(`{"email":"new@example.com"}`); bytes.Contains(w2.Body.Bytes(), []byte(`"code":0`)) {
		t.Fatalf("expected cooldown rejection, got %s", w2.Body.String())
	}

	// 4. 错误验证码连续 5 次后作废（确保错码与真实码不同，不概率跳过）
	wrongCode := "000000"
	if sentCode == wrongCode {
		wrongCode = "111111"
	}
	for i := 0; i < emailCodeMaxFails-1; i++ {
		if err := verifyEmailCodeNonDestructive(t.Context(), "new@example.com", wrongCode); err != errEmailCodeMismatch {
			t.Fatalf("attempt %d expected mismatch, got %v", i+1, err)
		}
		if i == 0 {
			if ttl := rClient.TTL(emailCodeFailKeyPrefix + "new@example.com"); ttl <= 0 {
				t.Fatalf("expected failKey to have positive TTL, got %v", ttl)
			}
		}
	}
	if err := verifyEmailCodeNonDestructive(t.Context(), "new@example.com", wrongCode); err != errEmailCodeTooManyFails {
		t.Fatalf("expected too many fails, got %v", err)
	}
	if err := verifyEmailCodeNonDestructive(t.Context(), "new@example.com", sentCode); err != errEmailCodeMismatch {
		t.Fatalf("expected invalidated code to fail even with right value, got %v", err)
	}

	// 5. 达到邮箱日上限与 IP 小时上限时拒绝发码，且 TTL 已补齐
	quotaEmail := "quota@example.com"
	if err := rClient.Set(emailDailyKeyPrefix+quotaEmail, strconv.Itoa(emailDailyLimit)); err != nil {
		t.Fatal(err)
	}
	if err := reserveEmailSendQuota(t.Context(), quotaEmail, "ip|1.2.3.4"); err == nil {
		t.Fatal("expected daily limit rejection")
	}
	if ttl := rClient.TTL(emailDailyKeyPrefix + quotaEmail); ttl <= 0 {
		t.Fatalf("expected incrWithTTL to heal missing TTL on dayKey, got %v", ttl)
	}
	ipEmail := "ip-limit@example.com"
	if err := rClient.Set(emailIPKeyPrefix+"ip|5.6.7.8", strconv.Itoa(emailIPHourlyLimit)); err != nil {
		t.Fatal(err)
	}
	if err := reserveEmailSendQuota(t.Context(), ipEmail, "ip|5.6.7.8"); err == nil {
		t.Fatal("expected IP hourly limit rejection")
	}
	if ttl := rClient.TTL(emailIPKeyPrefix + "ip|5.6.7.8"); ttl <= 0 {
		t.Fatalf("expected incrWithTTL to heal missing TTL on ipKey, got %v", ttl)
	}
	if rClient.Exists(emailDailyKeyPrefix + ipEmail) {
		t.Fatal("IP limit rejection must not consume target email daily quota")
	}
}

func TestEmailCode_ConcurrentFailsAndCanceledRollback(t *testing.T) {
	origDB, origRdb := db.Mdb, db.Rdb
	origSend := sendVerificationMailFn
	conn, rClient := setupUserServiceTestDB(t)
	t.Cleanup(func() {
		rClient.Close()
		db.Mdb, db.Rdb = origDB, origRdb
		sendVerificationMailFn = origSend
	})
	if err := conn.AutoMigrate(&model.SMTPConfigRecord{}, &model.ViewerSettings{}, &model.ViewerInvite{}); err != nil {
		t.Fatal(err)
	}
	if err := conn.Create(&model.ViewerSettings{ID: 1, RegistrationMode: registrationPublic}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repobase.SaveSMTPConfig(model.SMTPConfig{
		Enabled:   true,
		Host:      "smtp.example.com",
		Port:      465,
		Security:  model.SMTPSecurityTLS,
		FromEmail: "noreply@example.com",
	}); err != nil {
		t.Fatal(err)
	}

	// 验证 GetSMTPConfig 已写入 Redis 缓存，且 SaveSMTPConfig 会清理旧缓存
	if _, err := repobase.GetSMTPConfig(); err != nil {
		t.Fatal(err)
	}
	if !rClient.Exists(config.SMTPConfigKey) {
		t.Fatal("expected GetSMTPConfig to populate Redis cache")
	}

	// 1. 发信过程中请求上下文被取消，失败回滚仍须清理冷却、验证码与日配额
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/register/email-code", UserHd.SendRegisterEmailCode)

	ctx, cancel := context.WithCancel(t.Context())
	sendVerificationMailFn = func(_ context.Context, _ model.SMTPConfig, _, _, _ string) error {
		cancel()
		return errors.New("smtp timeout after client cancel")
	}
	req := httptest.NewRequest(http.MethodPost, "/api/register/email-code", bytes.NewBufferString(`{"email":"cancel@example.com"}`)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if rClient.Exists(emailCodeCDKeyPrefix+"cancel@example.com") || rClient.Exists(emailCodeKeyPrefix+"cancel@example.com") {
		t.Fatal("expected cooldown and code keys rolled back even when request ctx was canceled")
	}
	if dayVal, err := rClient.Get(emailDailyKeyPrefix + "cancel@example.com"); err != nil || dayVal != "0" {
		t.Fatalf("expected day count rolled back to 0 even when request ctx was canceled, got %q err=%v", dayVal, err)
	}

	// 2. 并发提交错误验证码：5 次失败作废后，后续并发正确码亦不得放行
	const target = "race@example.com"
	if err := rClient.Set(emailCodeKeyPrefix+target, tokenDigest("654321")); err != nil {
		t.Fatal(err)
	}
	const workers = 20
	var wg sync.WaitGroup
	var mu sync.Mutex
	tooManyCount := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := verifyEmailCodeNonDestructive(context.Background(), target, "000000"); errors.Is(err, errEmailCodeTooManyFails) {
				mu.Lock()
				tooManyCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if tooManyCount != 1 {
		t.Fatalf("expected exactly 1 request to hit errEmailCodeTooManyFails and invalidate code, got %d", tooManyCount)
	}
	if rClient.Exists(emailCodeKeyPrefix + target) {
		t.Fatal("expected code key deleted atomically on 5th failure")
	}
	if err := verifyEmailCodeNonDestructive(context.Background(), target, "654321"); err == nil {
		t.Fatal("expected invalidated code rejected even with correct value")
	}
}
