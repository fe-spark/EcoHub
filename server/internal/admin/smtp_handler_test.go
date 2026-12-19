package admin

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/testutil"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestResolveSMTPPassword(t *testing.T) {
	curr := model.SMTPConfig{
		Host:     "smtp.qq.com",
		Port:     465,
		Security: model.SMTPSecurityTLS,
		Username: "alice@qq.com",
		Password: "secret",
	}

	// 目标未变且密码留空：复用原密码
	same := curr
	same.Host = "SMTP.QQ.COM"
	same.Password = ""
	if got := resolveSMTPPassword(same, curr); got != "secret" {
		t.Fatalf("expected saved password reused for identical target, got %q", got)
	}

	// 任意连接要素变化：不得复用原密码
	cases := []struct {
		name string
		edit func(*model.SMTPConfig)
	}{
		{"host changed", func(c *model.SMTPConfig) { c.Host = "smtp.other.com" }},
		{"port changed", func(c *model.SMTPConfig) { c.Port = 587 }},
		{"username changed", func(c *model.SMTPConfig) { c.Username = "bob@qq.com" }},
		{"security changed", func(c *model.SMTPConfig) { c.Security = model.SMTPSecurityStartTLS }},
	}
	for _, tc := range cases {
		next := curr
		next.Password = ""
		tc.edit(&next)
		if got := resolveSMTPPassword(next, curr); got != "" {
			t.Fatalf("%s: expected empty password, got %q", tc.name, got)
		}
	}

	// 显式填写新密码：直接使用新密码
	withNew := curr
	withNew.Host = "smtp.other.com"
	withNew.Password = "new-secret"
	if got := resolveSMTPPassword(withNew, curr); got != "new-secret" {
		t.Fatalf("expected explicit new password, got %q", got)
	}
}

func TestUpdateSiteSMTP_DoesNotLeakPasswordOnHostChange(t *testing.T) {
	prevDB := db.Mdb
	conn, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.AutoMigrate(&model.SMTPConfigRecord{}); err != nil {
		t.Fatal(err)
	}
	db.Mdb = conn
	t.Cleanup(func() { db.Mdb = prevDB })

	if err := repobase.SaveSMTPConfig(model.SMTPConfig{
		Enabled:   true,
		Host:      "smtp.qq.com",
		Port:      465,
		Security:  model.SMTPSecurityTLS,
		Username:  "alice@qq.com",
		Password:  "qq-auth-code",
		FromEmail: "alice@qq.com",
	}); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/manage/config/smtp", ManageHd.UpdateSiteSMTP)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/manage/config/smtp", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 仅修改发件人名称且留空密码：保留原密码
	w := post(`{"enabled":true,"host":"smtp.qq.com","port":465,"security":"tls","username":"alice@qq.com","password":"","fromEmail":"alice@qq.com","fromName":"EcoHub"}`)
	if !bytes.Contains(w.Body.Bytes(), []byte(`"hasPassword":true`)) {
		t.Fatalf("expected hasPassword=true when target unchanged, got %s", w.Body.String())
	}
	cfg, err := repobase.GetSMTPConfig()
	if err != nil || cfg.Password != "qq-auth-code" {
		t.Fatalf("expected password preserved, got %q err=%v", cfg.Password, err)
	}

	// 更换 host 且留空密码：清空密码，不把原密码带到新主机
	w2 := post(`{"enabled":true,"host":"smtp.other.com","port":465,"security":"tls","username":"alice@qq.com","password":"","fromEmail":"alice@qq.com","fromName":"EcoHub"}`)
	if !bytes.Contains(w2.Body.Bytes(), []byte(`"hasPassword":false`)) {
		t.Fatalf("expected hasPassword=false when host changed, got %s", w2.Body.String())
	}
	cfg2, err := repobase.GetSMTPConfig()
	if err != nil || cfg2.Password != "" {
		t.Fatalf("expected password cleared on host change, got %q err=%v", cfg2.Password, err)
	}
}
