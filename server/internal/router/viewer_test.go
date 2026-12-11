package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/testutil"
	"server/internal/user"
	"server/internal/utils"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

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
	check(http.MethodGet, "/api/manage/user/info", visitor, "", 200)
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
	site.SubscriptionsDisabled = true
	if err := repobase.SaveSiteBasic(site); err != nil {
		t.Fatal(err)
	}
	check(http.MethodGet, "/api/provide/tvbox", "", site.ProvideKey, 403)
	check(http.MethodGet, "/api/categories", "", site.ProvideKey, 403)
	check(http.MethodGet, "/api/categories", viewer, "", 200)
	if err := conn.Model(&model.User{}).Where("id = ?", 101).Update("status", 1).Error; err != nil {
		t.Fatal(err)
	}
	check(http.MethodGet, "/api/account/history", viewer, "", 401)
	check(http.MethodGet, "/api/account/history", secondSession, "", 401)
	check(http.MethodGet, "/api/categories", viewer, "", 401)
}
