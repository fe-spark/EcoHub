package middleware

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/testutil"
	"server/internal/user"
	"server/internal/utils"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

func TestProvideKeyGuard(t *testing.T) {
	if db.Rdb == nil {
		t.Skip("redis unavailable")
	}
	r := gin.New()
	r.Use(ProvideKeyGuard())
	r.GET("/api/provide/config", func(c *gin.Context) {
		dto.Success(AuthorizedProvideAccess(c).Mode, "success", c)
	})
	r.GET("/api/provide/app", func(c *gin.Context) {
		dto.Success("ok", "success", c)
	})

	// 1. 站点共享订阅（legacy）：无论前台是否需要登录，均免密钥直接放行
	legacyCfg, _ := json.Marshal(model.BasicConfig{PrivateAccess: true})
	_ = db.Rdb.Set(db.Cxt, config.SiteConfigBasic, legacyCfg, 0).Err()
	for _, path := range []string{"/api/provide/config", "/api/provide/app"} {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, path, nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("legacy mode %s expected 200, got %d body=%s", path, w.Code, w.Body.String())
		}
	}

	// 2. 仅账号专属订阅（account）：停用 /api/provide/app，无 key 401，非 s_ key 403
	accountCfg, _ := json.Marshal(model.BasicConfig{SubscriptionsRequireAccount: true})
	_ = db.Rdb.Set(db.Cxt, config.SiteConfigBasic, accountCfg, 0).Err()

	wApp := httptest.NewRecorder()
	reqApp, _ := http.NewRequest(http.MethodGet, "/api/provide/app", nil)
	r.ServeHTTP(wApp, reqApp)
	if wApp.Code != http.StatusForbidden {
		t.Fatalf("account mode app expected 403, got %d", wApp.Code)
	}

	wNoKey := httptest.NewRecorder()
	reqNoKey, _ := http.NewRequest(http.MethodGet, "/api/provide/config", nil)
	r.ServeHTTP(wNoKey, reqNoKey)
	if wNoKey.Code != http.StatusUnauthorized {
		t.Fatalf("account mode without key expected 401, got %d", wNoKey.Code)
	}

	wBadPrefix := httptest.NewRecorder()
	reqBadPrefix, _ := http.NewRequest(http.MethodGet, "/api/provide/config?key=not-personal", nil)
	r.ServeHTTP(wBadPrefix, reqBadPrefix)
	if wBadPrefix.Code != http.StatusForbidden {
		t.Fatalf("account mode with non-s_ key expected 403, got %d", wBadPrefix.Code)
	}

	// 3. 关闭第三方订阅（disabled）：全部 403
	disabledCfg, _ := json.Marshal(model.BasicConfig{SubscriptionsDisabled: true})
	_ = db.Rdb.Set(db.Cxt, config.SiteConfigBasic, disabledCfg, 0).Err()
	wDisabled := httptest.NewRecorder()
	reqDisabled, _ := http.NewRequest(http.MethodGet, "/api/provide/config", nil)
	r.ServeHTTP(wDisabled, reqDisabled)
	if wDisabled.Code != http.StatusForbidden {
		t.Fatalf("disabled mode expected 403, got %d", wDisabled.Code)
	}
}

func TestPrivateAccessGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(PrivateAccessGuard())
	r.GET("/api/test-front", func(c *gin.Context) {
		uid, _ := c.Get("user_id")
		dto.Success(uid, "ok", c)
	})

	// 1. 未开启前台需登录，无任何凭证应直接通过
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/api/test-front", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 when private access disabled, got %d", w.Code)
	}

	if db.Rdb != nil {
		testCfg := model.BasicConfig{PrivateAccess: true}
		data, _ := json.Marshal(testCfg)
		_ = db.Rdb.Set(db.Cxt, config.SiteConfigBasic, data, 0).Err()

		// 2. 开启前台需登录，无凭据访问 -> 401
		w1 := httptest.NewRecorder()
		req1, _ := http.NewRequest(http.MethodGet, "/api/test-front", nil)
		r.ServeHTTP(w1, req1)
		if w1.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 without auth, got %d", w1.Code)
		}

		// 3. 携带 ?key= 参数同样拒绝 -> 401
		w2 := httptest.NewRecorder()
		req2, _ := http.NewRequest(http.MethodGet, "/api/test-front?key=anything", nil)
		r.ServeHTTP(w2, req2)
		if w2.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 with key only, got %d", w2.Code)
		}

		// 4. 携带仅 JWT 签名合法但 Redis 无凭据的伪造/注销 Token -> 401，且携带 Cookie 时清理失效 Cookie
		forgedToken, _ := utils.GenToken(999, "fakeUser", 2)
		w3 := httptest.NewRecorder()
		req3, _ := http.NewRequest(http.MethodGet, "/api/test-front", nil)
		req3.AddCookie(&http.Cookie{Name: config.AuthCookieName, Value: forgedToken})
		r.ServeHTTP(w3, req3)
		if w3.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for token not present in redis, got %d", w3.Code)
		}
		cleared := false
		for _, ck := range w3.Result().Cookies() {
			if ck.Name == config.AuthCookieName && ck.MaxAge < 0 {
				cleared = true
				break
			}
		}
		if !cleared {
			t.Errorf("expected stale %s cookie to be cleared on 401", config.AuthCookieName)
		}

		// 4b. 仅携带 Authorization 头且无 Cookie 时，不额外下发清除 Cookie 头
		w3b := httptest.NewRecorder()
		req3b, _ := http.NewRequest(http.MethodGet, "/api/test-front", nil)
		req3b.Header.Set("Authorization", "Bearer "+forgedToken)
		r.ServeHTTP(w3b, req3b)
		if w3b.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 for forged bearer token, got %d", w3b.Code)
		}
		for _, ck := range w3b.Result().Cookies() {
			if ck.Name == config.AuthCookieName {
				t.Errorf("did not expect Set-Cookie for %s when request carried no cookie", config.AuthCookieName)
			}
		}

		// 5. 携带 Redis 同步有效的合法 Token -> 200
		_ = user.SaveUserToken(forgedToken, 999, model.UserRoleVisitor)
		w4 := httptest.NewRecorder()
		req4, _ := http.NewRequest(http.MethodGet, "/api/test-front", nil)
		req4.Header.Set("Authorization", "Bearer "+forgedToken)
		r.ServeHTTP(w4, req4)
		if w4.Code != http.StatusOK {
			t.Errorf("expected 200 for valid token in redis, got %d", w4.Code)
		}
		_ = user.ClearUserToken(999)
	}
}

func TestHlsCleanGuard(t *testing.T) {
	if db.Rdb == nil {
		t.Skip("redis unavailable")
	}
	resetProvideKeyRateLimit()
	t.Cleanup(resetProvideKeyRateLimit)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(HlsCleanGuard())
	r.GET("/api/hls/clean", func(c *gin.Context) {
		dto.Success("ok", "ok", c)
	})

	// 1. 前台公开时直接放行
	publicCfg, _ := json.Marshal(model.BasicConfig{PrivateAccess: false, SubscriptionsDisabled: true})
	_ = db.Rdb.Set(db.Cxt, config.SiteConfigBasic, publicCfg, 0).Err()
	wPub := httptest.NewRecorder()
	reqPub, _ := http.NewRequest(http.MethodGet, "/api/hls/clean", nil)
	r.ServeHTTP(wPub, reqPub)
	if wPub.Code != http.StatusOK {
		t.Fatalf("expected 200 when public, got %d", wPub.Code)
	}

	// 2. 前台需登录且为站点共享订阅（免密）时放行
	legacyCfg, _ := json.Marshal(model.BasicConfig{PrivateAccess: true})
	_ = db.Rdb.Set(db.Cxt, config.SiteConfigBasic, legacyCfg, 0).Err()
	wLegacy := httptest.NewRecorder()
	reqLegacy, _ := http.NewRequest(http.MethodGet, "/api/hls/clean", nil)
	r.ServeHTTP(wLegacy, reqLegacy)
	if wLegacy.Code != http.StatusOK {
		t.Fatalf("expected 200 in legacy subscription mode, got %d", wLegacy.Code)
	}

	// 3. 前台需登录且为仅账号专属订阅时：无凭据 401，非 s_ key 403
	accountCfg, _ := json.Marshal(model.BasicConfig{PrivateAccess: true, SubscriptionsRequireAccount: true})
	_ = db.Rdb.Set(db.Cxt, config.SiteConfigBasic, accountCfg, 0).Err()
	wNoAuth := httptest.NewRecorder()
	reqNoAuth, _ := http.NewRequest(http.MethodGet, "/api/hls/clean", nil)
	r.ServeHTTP(wNoAuth, reqNoAuth)
	if wNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth, got %d", wNoAuth.Code)
	}
	wBadKey := httptest.NewRecorder()
	reqBadKey, _ := http.NewRequest(http.MethodGet, "/api/hls/clean?key=wrong", nil)
	r.ServeHTTP(wBadKey, reqBadKey)
	if wBadKey.Code != http.StatusForbidden {
		t.Fatalf("expected 403 with invalid key, got %d", wBadKey.Code)
	}

	// 4. 关闭第三方订阅时仅认登录态
	disabledCfg, _ := json.Marshal(model.BasicConfig{PrivateAccess: true, SubscriptionsDisabled: true})
	_ = db.Rdb.Set(db.Cxt, config.SiteConfigBasic, disabledCfg, 0).Err()
	wDis := httptest.NewRecorder()
	reqDis, _ := http.NewRequest(http.MethodGet, "/api/hls/clean?key=s_anything", nil)
	r.ServeHTTP(wDis, reqDis)
	if wDis.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when subscriptions disabled and no login, got %d", wDis.Code)
	}
}

func TestProvideKey_RateLimit_AccountAndIPv6AndCap(t *testing.T) {
	resetProvideKeyRateLimit()
	t.Cleanup(resetProvideKeyRateLimit)
	gin.SetMode(gin.TestMode)

	// 1. 同一 /64 IPv6 地址归入同一限流桶
	for i := 0; i < provideKeyMaxFailures; i++ {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req, _ := http.NewRequest(http.MethodGet, "/api/provide/tvbox?key=wrong-key", nil)
		req.RemoteAddr = fmt.Sprintf("[2001:db8:85a3:1::%x]:12345", i+1)
		c.Request = req
		if _, _, _, ok := verifyAccountSubscriptionKey(c, "wrong-key"); ok {
			t.Fatalf("attempt %d should fail", i+1)
		}
	}
	w6 := httptest.NewRecorder()
	c6, _ := gin.CreateTestContext(w6)
	req6, _ := http.NewRequest(http.MethodGet, "/api/provide/tvbox?key=s_anything", nil)
	req6.RemoteAddr = "[2001:db8:85a3:1::ffff]:12345"
	c6.Request = req6
	if _, statusCode, _, ok := verifyAccountSubscriptionKey(c6, "s_anything"); ok || statusCode != http.StatusTooManyRequests {
		t.Fatalf("expected IPv6 /64 bucket to rate-limit after threshold, ok=%v status=%d", ok, statusCode)
	}

	// 2. 窗口期内超量独立 IP 注入不得突破 provideKeyMaxEntries 上限
	resetProvideKeyRateLimit()
	for i := 0; i < provideKeyMaxEntries+1000; i++ {
		ip := fmt.Sprintf("10.%d.%d.%d", (i>>16)&0xff, (i>>8)&0xff, i&0xff)
		recordProvideKeyFailure(ip)
	}
	provideKeyFailMu.Lock()
	gotLen := len(provideKeyFailState)
	provideKeyFailMu.Unlock()
	if gotLen > provideKeyMaxEntries {
		t.Fatalf("provideKeyFailState len=%d exceeds max %d", gotLen, provideKeyMaxEntries)
	}
}

func TestPrivateAccessGuard_VisitorMultiLogin(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	defer mr.Close()

	origRdb := db.Rdb
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	db.Rdb = client
	defer func() {
		_ = client.Close()
		db.Rdb = origRdb
	}()

	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := gdb.AutoMigrate(&model.User{}); err != nil {
		t.Fatalf("migrate user: %v", err)
	}
	const visitorID uint = 10099
	if err := gdb.Create(&model.User{
		Model:    gorm.Model{ID: visitorID},
		UserName: "guest_private",
		Status:   0,
		Role:     model.UserRoleVisitor,
	}).Error; err != nil {
		t.Fatalf("create visitor: %v", err)
	}
	origMdb := db.Mdb
	db.Mdb = gdb
	defer func() { db.Mdb = origMdb }()

	cfgData, _ := json.Marshal(model.BasicConfig{PrivateAccess: true})
	if err := db.Rdb.Set(db.Cxt, config.SiteConfigBasic, cfgData, 0).Err(); err != nil {
		t.Fatalf("seed site config: %v", err)
	}

	tokenA, _ := utils.GenToken(visitorID, "guest_private", model.UserRoleVisitor)
	tokenB, _ := utils.GenToken(visitorID, "guest_private", model.UserRoleVisitor)
	if err := user.SaveUserToken(tokenA, visitorID, model.UserRoleVisitor); err != nil {
		t.Fatalf("save tokenA: %v", err)
	}
	if err := user.SaveUserToken(tokenB, visitorID, model.UserRoleVisitor); err != nil {
		t.Fatalf("save tokenB: %v", err)
	}

	r := gin.New()
	r.Use(PrivateAccessGuard())
	r.GET("/api/home", func(c *gin.Context) {
		dto.Success("ok", "ok", c)
	})

	for name, tok := range map[string]string{"deviceA": tokenA, "deviceB": tokenB} {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, "/api/home", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s expected 200 under PrivateAccessGuard, got %d body=%s", name, w.Code, w.Body.String())
		}

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = req
		if !HasValidPrivateRequestAuth(c) {
			t.Fatalf("%s expected HasValidPrivateRequestAuth=true", name)
		}
	}
}
