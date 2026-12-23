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

func TestGetPublicChannels_NeverFiltersHTTPStreams(t *testing.T) {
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
		c.Request.Header.Set("X-Forwarded-Proto", "https")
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

	// 无论 App 还是 Web 浏览器，在 HTTPS 请求下都完整保留全部频道与 http:// 线路
	for _, ua := range []string{
		"EcoHub-OHOS/1.5.3",
		"Mozilla/5.0 Chrome/131.0.0.0 Safari/537.36",
	} {
		page := decodePage(t, ua)
		if page.TotalChannels != 2 || len(page.Channels) != 2 || len(page.Channels[0].Streams) != 2 {
			t.Fatalf("expected UA %q to keep all channels and http streams, got %+v", ua, page)
		}
	}
}
