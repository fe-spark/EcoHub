package live

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/testutil"
)

func TestResolveLiveHTTPSOnly_AppNeverFiltered(t *testing.T) {
	appUAs := []string{
		"EcoHub-App/1.2.2",
		"EcoHub-OHOS/1.5.3",
		"EcoHub-Android/1.0.0",
		"EcoHub-iOS/1.0.0",
		"EcoHub/3.4.0",
	}

	for _, ua := range appUAs {
		c, _ := testutil.NewTestContext(http.MethodGet, "/api/live/channels?httpsOnly=1")
		c.Request.TLS = &tls.ConnectionState{}
		c.Request.RemoteAddr = "127.0.0.1:12345"
		c.Request.Header.Set("X-Forwarded-Proto", "https")
		c.Request.Header.Set("User-Agent", ua)
		if resolveLiveHTTPSOnly(c) {
			t.Fatalf("expected resolveLiveHTTPSOnly=false for app UA %q", ua)
		}
	}

	// 浏览器与 SSR 在 HTTPS 部署环境下仍自动过滤 http:// 混合内容
	nonAppUAs := []string{
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36",
		"EcoHub-SSR/1.0",
	}
	for _, ua := range nonAppUAs {
		c, _ := testutil.NewTestContext(http.MethodGet, "/api/live/channels")
		c.Request.RemoteAddr = "127.0.0.1:12345"
		c.Request.Header.Set("X-Forwarded-Proto", "https")
		c.Request.Header.Set("User-Agent", ua)
		if !resolveLiveHTTPSOnly(c) {
			t.Fatalf("expected resolveLiveHTTPSOnly=true for non-app HTTPS UA %q", ua)
		}
	}
}

func TestGetPublicChannels_AppKeepsHTTPStreamsUnderHTTPS(t *testing.T) {
	setupLiveTestEnv(t)

	_, warn, err := LiveSvc.SaveSource(model.LiveSourceSaveReq{
		Name: "混合协议源",
		Kind: model.LiveSourceKindManual,
		Content: strings.Join([]string{
			"央视,#genre#",
			"CCTV1,http://plain.example/cctv1.m3u8#https://tls.example/cctv1.m3u8",
			"CCTV11,http://plain.example/cctv11.m3u8",
		}, "\n"),
		Enabled: true,
		Sort:    1,
	})
	if err != nil || warn != "" {
		t.Fatalf("SaveSource failed: err=%v warn=%s", err, warn)
	}

	decodePage := func(t *testing.T, ua string) model.LiveChannelsPagePayload {
		t.Helper()
		c, w := testutil.NewTestContext(http.MethodGet, "/api/live/channels")
		c.Request.TLS = &tls.ConnectionState{}
		c.Request.Header.Set("User-Agent", ua)
		LiveHd.GetPublicChannels(c)
		resp := testutil.DecodeResponse(t, w)
		if resp.Code != dto.SUCCESS {
			t.Fatalf("GetPublicChannels failed: code=%d msg=%q", resp.Code, resp.Msg)
		}
		raw, err := json.Marshal(resp.Data)
		if err != nil {
			t.Fatalf("marshal data: %v", err)
		}
		var page model.LiveChannelsPagePayload
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatalf("unmarshal page: %v", err)
		}
		return page
	}

	// 1. App 客户端在 HTTPS 请求下保留全部频道与 http:// 线路
	appPage := decodePage(t, "EcoHub-OHOS/1.5.3")
	if appPage.TotalChannels != 2 || len(appPage.Channels) != 2 {
		t.Fatalf("expected app to receive all 2 channels, got %+v", appPage)
	}
	if len(appPage.Channels[0].Streams) != 2 {
		t.Fatalf("expected app CCTV1 to keep both http and https streams, got %+v", appPage.Channels[0].Streams)
	}

	// 2. Web 浏览器在 HTTPS 请求下仍过滤纯 http 频道与线路
	webPage := decodePage(t, "Mozilla/5.0 Chrome/131.0.0.0 Safari/537.36")
	if webPage.TotalChannels != 1 || len(webPage.Channels) != 1 || len(webPage.Channels[0].Streams) != 1 {
		t.Fatalf("expected web HTTPS to filter plain http streams, got %+v", webPage)
	}
}
