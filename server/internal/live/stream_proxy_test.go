package live

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestShouldProxyStream(t *testing.T) {
	if !shouldProxyStream("https://example.com/m3u", "http://cdn.example.com/live.m3u8") {
		t.Fatal("公网 http 流应反代")
	}
	if !shouldProxyStream("http://127.0.0.1:8080/m3u", "http://127.0.0.1:8080/live.m3u8") {
		t.Fatal("与托管源同源的内网 http 流应反代")
	}
	if shouldProxyStream("https://example.com/m3u", "http://127.0.0.1:9999/secret.m3u8") {
		t.Fatal("跨源内网 http 流不应反代")
	}
	if shouldProxyStream("http://169.254.169.254/m3u", "http://169.254.169.254/latest/meta-data/") {
		t.Fatal("云元数据地址不应反代")
	}
	if shouldProxyStream("https://example.com/m3u", "https://cdn.example.com/live.m3u8") {
		t.Fatal("https 流无需反代")
	}
}

func TestRewritePlaylistURIs(t *testing.T) {
	base, _ := url.Parse("http://cdn.example.com/live/index.m3u8")
	playlist := []byte("#EXTM3U\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n" +
		"#EXTINF:6,\nseg1.ts\n" +
		"#EXTINF:6,\nhttp://other.example.com/seg2.ts\n" +
		"#EXTINF:6,\nhttp://127.0.0.1:9999/secret.ts\n")
	out := string(rewritePlaylistURIs(playlist, base))

	if strings.Contains(out, "\nseg1.ts") || strings.Contains(out, "URI=\"key.bin\"") {
		t.Fatalf("相对 URI 应改写为签名同源地址:\n%s", out)
	}
	if strings.Count(out, "/api/live/stream-seg?") != 3 {
		t.Fatalf("应改写 3 个 URI:\n%s", out)
	}
	if !strings.Contains(out, "http://127.0.0.1:9999/secret.ts") {
		t.Fatalf("跨源内网 URI 不应改写:\n%s", out)
	}

	// 改写出的签名地址可校验还原，且篡改后失效
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "/api/live/stream-seg?") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil {
			t.Fatal(err)
		}
		target, err := verifySignedStreamTarget(u.Query().Get("u"), u.Query().Get("e"), u.Query().Get("s"))
		if err != nil {
			t.Fatalf("签名校验失败: %v", err)
		}
		if target != "http://cdn.example.com/live/seg1.ts" && target != "http://other.example.com/seg2.ts" {
			t.Fatalf("还原目标异常: %s", target)
		}
		if _, err := verifySignedStreamTarget(u.Query().Get("u"), u.Query().Get("e"), "deadbeef"); err == nil {
			t.Fatal("篡改签名应校验失败")
		}
	}
}

func TestServeProxiedStream_PlaylistAndSegment(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mux := http.NewServeMux()
	mux.HandleFunc("/live.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:6,\nseg.ts\n"))
	})
	mux.HandleFunc("/seg.ts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte("segment-bytes"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	target := srv.URL + "/live.m3u8"
	h := computeStreamHash(target)
	resetProxiedStreamsIfVersion(liveChannelsCache.version(), map[string]streamProxyEntry{
		h: {targetURL: target},
	})
	defer invalidateProxiedStreams()

	// 白名单清单反代：URI 改写为签名同源地址
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/live/stream/"+h, nil)
	c.Params = gin.Params{{Key: "hash", Value: h}}
	LiveHd.ServeProxiedStream(c)
	if w.Code != http.StatusOK {
		t.Fatalf("清单反代状态码异常: %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "/api/live/stream-seg?") || strings.Contains(body, "\nseg.ts") {
		t.Fatalf("清单 URI 未改写:\n%s", body)
	}

	// 签名分片反代透传内容
	segPath := strings.TrimSpace(strings.Split(body, "\n")[2])
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, segPath, nil)
	LiveHd.ServeProxiedStreamSegment(c2)
	if w2.Code != http.StatusOK || w2.Body.String() != "segment-bytes" {
		t.Fatalf("分片反代异常: %d %q", w2.Code, w2.Body.String())
	}

	// 未登记 hash 与无签名请求应拒绝
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest(http.MethodGet, "/api/live/stream/unknown", nil)
	c3.Params = gin.Params{{Key: "hash", Value: "unknown"}}
	LiveHd.ServeProxiedStream(c3)
	c3.Writer.WriteHeaderNow()
	if w3.Code != http.StatusNotFound {
		t.Fatalf("未登记线路应 404，实际 %d", w3.Code)
	}
	w4 := httptest.NewRecorder()
	c4, _ := gin.CreateTestContext(w4)
	c4.Request = httptest.NewRequest(http.MethodGet, "/api/live/stream-seg?u=aHR0cDovL2V4YW1wbGUuY29tL3NlZy50cw&e=9999999999&s=bad", nil)
	LiveHd.ServeProxiedStreamSegment(c4)
	c4.Writer.WriteHeaderNow()
	if w4.Code != http.StatusForbidden {
		t.Fatalf("无签名分片应 403，实际 %d", w4.Code)
	}
}
