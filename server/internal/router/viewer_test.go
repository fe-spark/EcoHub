package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/sourcecatalog"
	"server/internal/testutil"
	"server/internal/user"
	"server/internal/utils"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAccountSubscriptionLifecycle(t *testing.T) {
	conn, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.AutoMigrate(model.AllModels...); err != nil {
		t.Fatal(err)
	}
	cache := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	oldDB, oldRedis := db.Mdb, db.Rdb
	db.Mdb, db.Rdb = conn, redisClient
	t.Cleanup(func() { db.Mdb, db.Rdb = oldDB, oldRedis; _ = redisClient.Close() })

	admin := model.User{Model: gorm.Model{ID: config.UserIdInitialVal}, UserName: "root", Role: model.UserRoleAdmin}
	owner := model.User{Model: gorm.Model{ID: 500}, UserName: "viewer", Role: model.UserRoleViewer, Salt: "test-salt"}
	owner.Password = utils.PasswordEncrypt("test-owner-password", owner.Salt)
	for _, entry := range []model.User{admin, owner} {
		if err := conn.Create(&entry).Error; err != nil {
			t.Fatal(err)
		}
	}
	auth, err := utils.GenToken(admin.ID, admin.UserName, admin.Role)
	if err != nil {
		t.Fatal(err)
	}
	if err := user.SaveUserToken(auth, admin.ID, admin.Role); err != nil {
		t.Fatal(err)
	}
	site := model.BasicConfig{State: true, PrivateAccess: true, ProvideKey: "legacy-subscription-test", SubscriptionsRequireAccount: true}
	if err := repobase.SaveSiteBasic(site); err != nil {
		t.Fatal(err)
	}
	source := model.FilmSource{Id: "subscription_primary", Name: "订阅测试", Uri: "https://source.example/api", State: true}
	if err := conn.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	sourcecatalog.InvalidatePrimarySourceCache()
	sourcecatalog.InvalidateCollectSourceCatalog()
	t.Cleanup(sourcecatalog.InvalidatePrimarySourceCache)
	t.Cleanup(sourcecatalog.InvalidateCollectSourceCatalog)
	if err := sourcecatalog.SetPrimarySourceID(source.Id); err != nil {
		t.Fatal(err)
	}
	r := SetupRouter()
	call := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: config.AuthCookieName, Value: token})
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	const manage = "/api/manage/viewer/subscriptions/500"
	keyFrom := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		var res struct {
			Code int
			Data struct{ Key string }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Code != 0 || len(res.Data.Key) != 50 {
			t.Fatalf("subscription key was not returned: HTTP %d", rec.Code)
		}
		return res.Data.Key
	}
	requireStatus := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("HTTP %d, expected %d", w.Code, status)
		}
	}
	requireStatus(call(http.MethodGet, "/api/provide/tvbox", "", ""), http.StatusUnauthorized)
	requireStatus(call(http.MethodGet, "/api/provide/tvbox?key=legacy-subscription-test", "", ""), http.StatusForbidden)
	first := keyFrom(call(http.MethodPut, manage, auth, `{"expiresAt":null}`))
	get := call(http.MethodGet, manage, auth, "")
	if keyFrom(get) != first || !strings.Contains(get.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("admin cannot recover the saved key safely")
	}
	configWithKey := call(http.MethodGet, "/api/provide/tvbox?key="+first, "", "")
	requireStatus(configWithKey, http.StatusOK)
	if !strings.Contains(configWithKey.Body.String(), "/api/provide/vod?key="+first) {
		t.Fatal("TVBox configuration must propagate the account key to VOD requests")
	}
	requireStatus(call(http.MethodGet, "/api/categories?key="+first, "", ""), http.StatusForbidden)
	requireStatus(call(http.MethodGet, "/api/account/history?key="+first, "", ""), http.StatusUnauthorized)
	requireStatus(call(http.MethodGet, "/api/provide/app?key="+first, "", ""), http.StatusForbidden)
	expires := time.Now().UTC().Truncate(time.Second).Add(24*time.Hour + 777*time.Millisecond)
	issued := keyFrom(call(http.MethodPut, manage, auth, fmt.Sprintf(`{"expiresAt":%q}`, expires.Format(time.RFC3339Nano))))
	var saved model.ViewerSubscription
	if err := conn.First(&saved, owner.ID).Error; err != nil || saved.ExpiresAt == nil || saved.ExpiresAt.Nanosecond() != 0 {
		t.Fatalf("expected whole-second expiry, got %v, err %v", saved.ExpiresAt, err)
	}
	renew := fmt.Sprintf(`{"days":7,"previousExpiry":%q}`, expires.Format(time.RFC3339Nano))
	if keyFrom(call(http.MethodPost, manage+"/renew", auth, renew)) != issued {
		t.Fatal("renewal changed the subscription key")
	}
	if strings.Contains(call(http.MethodPost, manage+"/renew", auth, renew).Body.String(), `"code":0`) {
		t.Fatal("stale renewal charged twice")
	}
	secret := config.JwtSecret
	config.JwtSecret = "rotated-secret-for-test"
	valid, checkErr := user.ValidateViewerSubscription(t.Context(), issued)
	config.JwtSecret = secret
	if valid || checkErr != nil {
		t.Fatalf("old key survived secret rotation: valid=%v err=%v", valid, checkErr)
	}
	if err := conn.Model(&saved).Update("encrypted_key", []byte("unreadable")).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(call(http.MethodGet, manage, auth, "").Body.String(), `"requiresReissue":true`) {
		t.Fatal("unreadable key needs a visible recovery action")
	}
	second := keyFrom(call(http.MethodPut, manage, auth, `{}`))
	if first == second {
		t.Fatal("rotation should replace the key")
	}
	requireStatus(call(http.MethodGet, "/api/provide/tvbox?key="+first, "", ""), http.StatusForbidden)
	requireStatus(call(http.MethodGet, "/api/provide/tvbox?key="+second, "", ""), http.StatusOK)
	if err := conn.Model(&model.ViewerSubscription{}).Where("user_id = ?", owner.ID).Update("expires_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	requireStatus(call(http.MethodGet, "/api/provide/tvbox?key="+second, "", ""), http.StatusForbidden)
	third := keyFrom(call(http.MethodPut, manage, auth, `{}`))
	requireStatus(call(http.MethodDelete, manage, auth, ""), http.StatusOK)
	requireStatus(call(http.MethodGet, "/api/provide/tvbox?key="+third, "", ""), http.StatusForbidden)
	fourth := keyFrom(call(http.MethodPut, manage, auth, `{}`))
	id := owner.ID
	for _, status := range []int{1, 0} {
		if err := user.UserSvc.UpdateUser(admin.ID, admin.Role, model.UserUpdatePayload{ID: id, Status: &status}); err != nil {
			t.Fatal(err)
		}
	}
	requireStatus(call(http.MethodGet, "/api/provide/tvbox?key="+fourth, "", ""), http.StatusForbidden)
	final := keyFrom(call(http.MethodPut, manage, auth, `{}`))
	site.PrivateAccess = false
	if err := repobase.SaveSiteBasic(site); err != nil {
		t.Fatal(err)
	}
	requireStatus(call(http.MethodGet, "/api/provide/tvbox", "", ""), http.StatusUnauthorized)
	requireStatus(call(http.MethodGet, "/api/provide/tvbox?key="+final, "", ""), http.StatusOK)
	site.SubscriptionsDisabled = true
	if err := repobase.SaveSiteBasic(site); err != nil {
		t.Fatal(err)
	}
	requireStatus(call(http.MethodGet, "/api/provide/tvbox?key="+final, "", ""), http.StatusForbidden)
}

func TestViewerAccountAndSubscriptionBoundaries(t *testing.T) {
	conn, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.AutoMigrate(model.AllModels...); err != nil {
		t.Fatal(err)
	}
	cache := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	prevDB, prevRedis := db.Mdb, db.Rdb
	db.Mdb, db.Rdb = conn, client
	t.Cleanup(func() {
		db.Mdb, db.Rdb = prevDB, prevRedis
		_ = client.Close()
	})
	site := model.BasicConfig{State: true, PrivateAccess: true, ProvideKey: "a-valid-subscription-test-key"}
	if err := repobase.SaveSiteBasic(site); err != nil {
		t.Fatal(err)
	}
	makeToken := func(id uint, role int) string {
		t.Helper()
		if err := conn.Create(&model.User{Model: gorm.Model{ID: id}, Role: role, UserName: "test"}).Error; err != nil {
			t.Fatal(err)
		}
		token, err := utils.GenToken(id, "test", role)
		if err != nil {
			t.Fatal(err)
		}
		if err := user.SaveUserToken(token, id, role); err != nil {
			t.Fatal(err)
		}
		return token
	}
	viewer := makeToken(101, model.UserRoleViewer)
	other := makeToken(102, model.UserRoleViewer)
	visitor := makeToken(103, model.UserRoleVisitor)
	router := SetupRouter()
	request := func(method, path, token, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Provide-Key", key)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: config.AuthCookieName, Value: token})
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	check := func(method, path, token, key string, status int) {
		t.Helper()
		if got := request(method, path, token, key, ""); got.Code != status {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, got.Code, status, got.Body)
		}
	}
	check(http.MethodGet, "/api/manage/user/info", viewer, "", 403)
	check(http.MethodPost, "/api/manage/user/profile", viewer, "", 403)
	check(http.MethodGet, "/api/manage/user/info", visitor, "", 403)
	check(http.MethodGet, "/api/account/info", viewer, "", 200)
	check(http.MethodGet, "/api/account/favorites", "", site.ProvideKey, 401)
	check(http.MethodGet, "/api/categories", "", site.ProvideKey, 200)
	if err := conn.Exec("INSERT INTO film_index (mid, name) VALUES (23, '同步测试影片')").Error; err != nil {
		t.Fatal(err)
	}
	res := request(http.MethodPut, "/api/account/favorites/23", viewer, "", "")
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"code":0`) {
		t.Fatalf("add favorite: %d %s", res.Code, res.Body)
	}
	if got := request(http.MethodGet, "/api/account/favorites", other, "", ""); !strings.Contains(got.Body.String(), `"total":0`) {
		t.Fatalf("another account received favorites: %s", got.Body)
	}
	secondSession, err := utils.GenToken(101, "test", model.UserRoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	if err := user.SaveUserToken(secondSession, 101, model.UserRoleViewer); err != nil {
		t.Fatal(err)
	}
	if got := request(http.MethodGet, "/api/account/favorites", secondSession, "", ""); !strings.Contains(got.Body.String(), `"total":1`) {
		t.Fatalf("second session did not receive favorite: %s", got.Body)
	}
	res = request(http.MethodPut, "/api/account/history/23", viewer, "", `{"currentTime":72,"duration":900,"episodeIndex":1,"baseRevision":""}`)
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"code":0`) {
		t.Fatalf("save progress: %d %s", res.Code, res.Body)
	}
	if got := request(http.MethodGet, "/api/account/history", secondSession, "", ""); !strings.Contains(got.Body.String(), `"currentTime":72`) {
		t.Fatalf("second session did not receive progress: %s", got.Body)
	}
	if got := request(http.MethodGet, "/api/account/history", other, "", ""); !strings.Contains(got.Body.String(), `"data":[]`) {
		t.Fatalf("another account received history: %s", got.Body)
	}
	if got := request(http.MethodPut, "/api/account/history/23", secondSession, "", `{"currentTime":10,"baseRevision":""}`); got.Code != 409 {
		t.Fatalf("stale progress should conflict: %d %s", got.Code, got.Body)
	}
	t.Run("paged history reaches older records and isolates batch deletes", func(t *testing.T) {
		var rows []model.WatchProgress
		for i := int64(1000); i < 1201; i++ {
			rows = append(rows, model.WatchProgress{UserID: 101, Mid: i, UpdatedAt: time.Now().Add(time.Hour), Revision: "v1"})
		}
		if err := conn.CreateInBatches(rows, 50).Error; err != nil {
			t.Fatal(err)
		}
		defer conn.Where("user_id = ? AND mid >= ?", 101, 1000).Delete(&model.WatchProgress{})
		for _, path := range []string{"/api/account/history?current=9&pageSize=24", "/api/account/history?current=1&keyword=同步测试"} {
			got := request(http.MethodGet, path, viewer, "", "")
			if !strings.Contains(got.Body.String(), "同步测试影片") {
				t.Fatalf("old record missing at %s", path)
			}
		}
		request(http.MethodPost, "/api/account/history/remove", other, "", `{"ids":["23"]}`)
		got := request(http.MethodGet, "/api/account/history?mid=23", viewer, "", "")
		if !strings.Contains(got.Body.String(), "同步测试影片") {
			t.Fatal("cross-account batch removal")
		}
	})
	site.SubscriptionsDisabled = true
	if err := repobase.SaveSiteBasic(site); err != nil {
		t.Fatal(err)
	}
	check(http.MethodGet, "/api/provide/tvbox", "", site.ProvideKey, 403)
	check(http.MethodGet, "/api/categories", "", site.ProvideKey, 403)
	check(http.MethodGet, "/api/categories", viewer, "", 200)
	check(http.MethodGet, "/api/categories", viewer, site.ProvideKey, 200)
	if err := conn.Model(&model.User{}).Where("id = ?", 101).Update("status", 1).Error; err != nil {
		t.Fatal(err)
	}
	check(http.MethodGet, "/api/account/history", viewer, "", 401)
	check(http.MethodGet, "/api/account/history", secondSession, "", 401)
	check(http.MethodGet, "/api/categories", viewer, "", 401)

	admin := makeToken(104, model.UserRoleAdmin)
	requireSuccess := func(res *httptest.ResponseRecorder) {
		t.Helper()
		if res.Code != 200 || !strings.Contains(res.Body.String(), `"code":0`) {
			t.Fatalf("unexpected response: %d %s", res.Code, res.Body)
		}
	}
	requireSuccess(request(http.MethodPut, "/api/manage/viewer/settings", admin, "", `{"registrationMode":"approval"}`))
	const registration = `{"userName":"pending-viewer","email":"pending-viewer@example.test","password":"test-password-12"}`
	for _, email := range []string{"", "invalid", "张三 <test@example.com>"} {
		bad := strings.Replace(registration, "pending-viewer@example.test", email, 1)
		if got := request(http.MethodPost, "/api/register", "", "", bad); !strings.Contains(got.Body.String(), "邮箱") {
			t.Fatalf("invalid email accepted: %s", got.Body)
		}
	}
	res = request(http.MethodPost, "/api/register", "", "", strings.Replace(registration, "@example.test", "＠example。test", 1))
	requireSuccess(res)
	if !strings.Contains(res.Body.String(), `"pendingApproval":true`) || len(res.Result().Cookies()) != 0 {
		t.Fatal("pending registration should not create a session")
	}
	var pending model.User
	if err := conn.Where("user_name = ?", "pending-viewer").First(&pending).Error; err != nil || pending.Status != model.UserStatusPendingApproval {
		t.Fatalf("pending registration was not stored: %v", err)
	}
	res = request(http.MethodPost, "/api/login", "", "", registration)
	if !strings.Contains(res.Body.String(), "等待管理员审核") || len(res.Result().Cookies()) != 0 {
		t.Fatal("pending account was allowed to sign in")
	}
	path := fmt.Sprintf("/api/manage/viewer/registrations/%d/review", pending.ID)
	check(http.MethodPost, path, other, "", 403)
	requireSuccess(request(http.MethodPost, path, admin, "", `{"approve":true}`))
	requireSuccess(request(http.MethodPost, "/api/login", "", "", registration))
	res = request(http.MethodPost, "/api/login", "", "", `{"userName":"pending-viewer＠example．test","password":"test-password-12","clientDevice":{"type":"phone","platform":"Android","model":"Example Model"}}`)
	requireSuccess(res)
	var mobileToken string
	for _, cookie := range res.Result().Cookies() {
		if cookie.Name == config.AuthCookieName {
			mobileToken = cookie.Value
		}
	}
	devices := request(http.MethodGet, "/api/account/devices", mobileToken, "", "")
	requireSuccess(devices)
	if !strings.Contains(devices.Body.String(), "Example Model · Android · 客户端") || !strings.Contains(devices.Body.String(), `"deviceType":"phone"`) {
		t.Fatalf("missing client device: %s", devices.Body)
	}
	res = request(http.MethodPost, path, admin, "", `{"approve":false,"reason":"测试原因"}`)
	if strings.Contains(res.Body.String(), `"code":0`) {
		t.Fatal("rejection must not delete an already approved account")
	}

	if got := request(http.MethodPost, "/api/register", "", "", strings.Replace(strings.Replace(registration, "pending-viewer", "new-viewer", 1), "pending-viewer@example.test", "PENDING-VIEWER@EXAMPLE.TEST", 1)); !strings.Contains(got.Body.String(), "邮箱已被") {
		t.Fatalf("duplicate email: %s", got.Body)
	}
	const rejectedRegistration = `{"userName":"rejected-viewer","email":"rejected-viewer@example.test","password":"test-password-12"}`
	const wrongPassword = `{"userName":"rejected-viewer","email":"rejected-viewer@example.test","password":"different-password"}`
	requireSuccess(request(http.MethodPost, "/api/register", "", "", rejectedRegistration))
	var rejected model.User
	if err := conn.Where("user_name = ?", "rejected-viewer").First(&rejected).Error; err != nil {
		t.Fatal(err)
	}
	reviewPath := fmt.Sprintf("/api/manage/viewer/registrations/%d/review", rejected.ID)
	requireSuccess(request(http.MethodPost, reviewPath, admin, "", `{"approve":false,"reason":"测试原因"}`))
	if got := request(http.MethodPost, "/api/login", "", "", wrongPassword); strings.Contains(got.Body.String(), "注册申请未通过") {
		t.Fatal("review decision must not be disclosed with invalid credentials")
	}
	if got := request(http.MethodPost, "/api/login", "", "", rejectedRegistration); !strings.Contains(got.Body.String(), `"msg":"注册申请未通过"`) || !strings.Contains(got.Body.String(), `"reviewReason":"测试原因"`) || len(got.Result().Cookies()) != 0 {
		t.Fatalf("rejected applicant should see the decision without signing in: %s", got.Body)
	}
	if got := request(http.MethodPost, "/api/register", "", "", wrongPassword); strings.Contains(got.Body.String(), `"code":0`) {
		t.Fatal("reapplication must use the applicant's password")
	}
	if got := request(http.MethodPost, "/api/register", "", "", rejectedRegistration); !strings.Contains(got.Body.String(), `"pendingApproval":true`) {
		t.Fatalf("applicant should be able to reapply: %s", got.Body)
	}
	requireSuccess(request(http.MethodPost, reviewPath, admin, "", `{"approve":true}`))
	requireSuccess(request(http.MethodPost, "/api/login", "", "", rejectedRegistration))

	requireSuccess(request(http.MethodPut, "/api/manage/viewer/settings", admin, "", `{"registrationMode":"invite"}`))
	res = request(http.MethodPost, "/api/manage/viewer/invites", admin, "", `{"maxUses":2}`)
	requireSuccess(res)
	var invite struct {
		Data struct {
			ID   int    `json:"id"`
			Code string `json:"code"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &invite); err != nil || invite.Data.ID == 0 || len(invite.Data.Code) != 8 {
		t.Fatalf("expected a single invitation: %v", err)
	}
	invitePath := fmt.Sprintf("/api/manage/viewer/invites/%d", invite.Data.ID)
	check(http.MethodGet, invitePath+"/code", other, "", http.StatusForbidden)
	res = request(http.MethodGet, invitePath+"/code", admin, "", "")
	requireSuccess(res)
	if res.Header().Get("Cache-Control") != "no-store" || !strings.Contains(res.Body.String(), invite.Data.Code) {
		t.Fatal("administrator could not retrieve the saved invitation")
	}
	res = request(http.MethodGet, "/api/manage/viewer/invites", admin, "", "")
	requireSuccess(res)
	if strings.Contains(res.Body.String(), invite.Data.Code) || !strings.Contains(res.Body.String(), `"canCopy":true`) {
		t.Fatal("invitation list must offer copying without returning the invitation code")
	}
	invited := fmt.Sprintf(`{"userName":"invited-viewer","email":"invited-viewer@example.test","password":"test-password-12","inviteCode":%q}`, invite.Data.Code)
	requireSuccess(request(http.MethodPost, "/api/register", "", "", invited))
	requireSuccess(request(http.MethodDelete, invitePath, admin, "", ""))
	var count int64
	if err := conn.Model(&model.ViewerInvite{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("invitation should be physically deleted: count=%d error=%v", count, err)
	}
	requireSuccess(request(http.MethodPost, "/api/login", "", "", invited))
	res = request(http.MethodPost, "/api/register", "", "", strings.Replace(invited, "invited-viewer", "other-invited", 1))
	if strings.Contains(res.Body.String(), `"code":0`) {
		t.Fatal("a deleted invitation was accepted")
	}
}
