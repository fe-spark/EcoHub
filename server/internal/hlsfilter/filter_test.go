package hlsfilter

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"server/internal/infra/db"
	"server/internal/middleware"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/testutil"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func buildMainSegs(count, start int, dur int, prefix string) []string {
	lines := make([]string, 0, count*2)
	for i := 0; i < count; i++ {
		lines = append(lines, fmt.Sprintf("#EXTINF:%d,", dur))
		lines = append(lines, fmt.Sprintf("%s%04d.ts", prefix, start+i))
	}
	return lines
}

func buildUnpaddedSegs(count, start, dur int, prefix string) []string {
	lines := make([]string, 0, count*2)
	for i := 0; i < count; i++ {
		lines = append(lines, fmt.Sprintf("#EXTINF:%d,", dur))
		lines = append(lines, fmt.Sprintf("%s%d.ts", prefix, start+i))
	}
	return lines
}

func buildSyntheticTsPacket(ptsSec float64, spsSuffix []byte) []byte {
	buf := make([]byte, tsPacketSize*4)

	// Packet 0: PAT -> PMT PID 0x0100
	p0 := buf[0:tsPacketSize]
	p0[0] = tsSyncByte
	p0[1] = 0x40
	p0[2] = 0x00
	p0[3] = 0x10
	p0[4] = 0x00 // pointer
	pat := p0[5:]
	pat[0] = 0x00
	pat[1] = 0xb0
	pat[2] = 13
	pat[8] = 0x00
	pat[9] = 0x01
	pat[10] = 0xe1
	pat[11] = 0x00

	// Packet 1: PMT -> Video PID 0x0101, H.264 (0x1b)
	p1 := buf[tsPacketSize : tsPacketSize*2]
	p1[0] = tsSyncByte
	p1[1] = 0x41
	p1[2] = 0x00
	p1[3] = 0x10
	p1[4] = 0x00
	pmt := p1[5:]
	pmt[0] = 0x02
	pmt[1] = 0xb0
	pmt[2] = 18
	pmt[10] = 0x00
	pmt[11] = 0x00
	pmt[12] = streamTypeH264
	pmt[13] = 0xe1
	pmt[14] = 0x01
	pmt[15] = 0x00
	pmt[16] = 0x00

	// Packet 2: Video PES with PTS + H.264 SPS
	p2 := buf[tsPacketSize*2 : tsPacketSize*3]
	p2[0] = tsSyncByte
	p2[1] = 0x41
	p2[2] = 0x01
	p2[3] = 0x10
	pes := p2[4:]
	pes[0], pes[1], pes[2] = 0x00, 0x00, 0x01
	pes[3] = 0xe0
	pes[7] = 0x80 // PTS present
	pes[8] = 5
	pts90k := uint64(ptsSec * 90000)
	pes[9] = byte(0x21 | (((pts90k >> 30) & 0x07) << 1))
	pes[10] = byte((pts90k >> 22) & 0xff)
	pes[11] = byte((((pts90k >> 15) & 0x7f) << 1) | 0x01)
	pes[12] = byte((pts90k >> 7) & 0xff)
	pes[13] = byte(((pts90k & 0x7f) << 1) | 0x01)
	es := pes[14:]
	es[0], es[1], es[2], es[3] = 0x00, 0x00, 0x00, 0x01
	es[4] = 0x67 // H.264 SPS NAL
	copy(es[5:], spsSuffix)
	ppsAt := 5 + len(spsSuffix)
	es[ppsAt], es[ppsAt+1], es[ppsAt+2], es[ppsAt+3] = 0x00, 0x00, 0x01, 0x68

	// Packet 3: sync packet
	buf[tsPacketSize*3] = tsSyncByte
	return buf
}

func TestStripM3u8Ads_Rule1AndMasterPassthrough(t *testing.T) {
	if r := StripM3u8Ads("not m3u8", ""); r.RemovedCount != 0 {
		t.Fatalf("expected 0 removed for non-m3u8")
	}
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1200000\n720p/index.m3u8\n"
	if r := StripM3u8Ads(master, "https://cdn.example/master.m3u8"); r.RemovedCount != 0 || r.Content != master {
		t.Fatalf("expected master passthrough")
	}

	var lines []string
	lines = append(lines, "#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:10")
	lines = append(lines, buildMainSegs(10, 1, 6, "seg")...)
	lines = append(lines, "#EXT-X-CUE-OUT:10", "#EXTINF:5,", "ad_01.ts", "#EXTINF:5,", "ad_02.ts", "#EXT-X-CUE-IN")
	lines = append(lines, buildMainSegs(5, 11, 6, "seg")...)
	lines = append(lines, "#EXTINF:4,", "https://ad.example/guanggao/slot.ts")
	lines = append(lines, buildMainSegs(5, 16, 6, "seg")...)
	lines = append(lines, "#EXT-X-ENDLIST")

	res := StripM3u8Ads(strings.Join(lines, "\n"), "https://cdn.example/vod/index.m3u8")
	if res.RemovedCount != 3 || res.RemovedDuration != 14 {
		t.Fatalf("unexpected result: count=%d dur=%v", res.RemovedCount, res.RemovedDuration)
	}
	if strings.Contains(res.Content, "ad_01.ts") || strings.Contains(res.Content, "guanggao") {
		t.Fatalf("ad segments remained in playlist")
	}
}

func TestStripM3u8Ads_CrossDirAndSameDirCarry(t *testing.T) {
	var lines []string
	lines = append(lines, "#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:10")
	lines = append(lines, "#EXTINF:5,", "/ads/pre01.ts", "#EXTINF:5,", "/ads/pre02.ts", "#EXT-X-DISCONTINUITY")
	lines = append(lines, buildMainSegs(15, 0, 6, "seg")...)
	lines = append(lines, "#EXT-X-DISCONTINUITY", "#EXTINF:5,", "/ads/mid01.ts", "#EXTINF:5,", "/ads/mid02.ts", "#EXT-X-DISCONTINUITY")
	lines = append(lines, buildMainSegs(15, 15, 6, "seg")...)
	lines = append(lines, "#EXT-X-DISCONTINUITY", "#EXTINF:5,", "/ads/post01.ts", "#EXT-X-ENDLIST")

	res := StripM3u8Ads(strings.Join(lines, "\r\n"), "https://cdn.example/movie/index.m3u8")
	if res.RemovedCount != 5 || res.RemovedDuration != 25 {
		t.Fatalf("unexpected cross-dir result: count=%d dur=%v", res.RemovedCount, res.RemovedDuration)
	}
	if !strings.Contains(res.Content, "\r\n") || strings.Contains(res.Content, "/ads/") || strings.Contains(res.Content, "#EXT-X-DISCONTINUITY") {
		t.Fatalf("unexpected cleaned cross-dir content:\n%s", res.Content)
	}

	var carryLines []string
	carryLines = append(carryLines, "#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:10")
	carryLines = append(carryLines, buildUnpaddedSegs(12, 988, 6, "clip_")...)
	carryLines = append(carryLines, "#EXT-X-DISCONTINUITY", "#EXTINF:5,", "clip_90001.ts", "#EXTINF:5,", "clip_90002.ts", "#EXT-X-DISCONTINUITY")
	carryLines = append(carryLines, buildUnpaddedSegs(12, 1000, 6, "clip_")...)
	carryLines = append(carryLines, "#EXT-X-ENDLIST")

	carryRes := StripM3u8Ads(strings.Join(carryLines, "\n"), "https://cdn.example/vod/index.m3u8")
	if carryRes.RemovedCount != 2 {
		t.Fatalf("expected 2 removed for carry-over island, got %d", carryRes.RemovedCount)
	}
	if strings.Contains(carryRes.Content, "clip_90001.ts") || !strings.Contains(carryRes.Content, "clip_999.ts") || !strings.Contains(carryRes.Content, "clip_1000.ts") {
		t.Fatalf("carry-over island cleanup mismatch")
	}
}

func TestStripM3u8Ads_SafetyFuse(t *testing.T) {
	var lines []string
	lines = append(lines, "#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:10")
	lines = append(lines, buildMainSegs(10, 0, 6, "seg")...)
	for i := 0; i < 4; i++ {
		lines = append(lines, "#EXTINF:5,", fmt.Sprintf("https://ad.example/guanggao/%d.ts", i))
	}
	lines = append(lines, "#EXT-X-ENDLIST")
	raw := strings.Join(lines, "\n")
	res := StripM3u8Ads(raw, "https://cdn.example/vod/index.m3u8")
	if res.RemovedCount != 0 || res.Content != raw {
		t.Fatalf("expected safety fuse to revert removal (>20%%)")
	}
}

func TestParseMpegTsHeaderAndProbe(t *testing.T) {
	pkt := buildSyntheticTsPacket(120.5, []byte{0x64, 0x00, 0x28, 0xac})
	sig := ParseMpegTsHeader(pkt)
	if !sig.HasPTS || sig.PTS < 120.49 || sig.PTS > 120.51 {
		t.Fatalf("unexpected PTS: %+v", sig)
	}
	if sig.CodecSig != "h264:640028ac" {
		t.Fatalf("unexpected codecSig: %s", sig.CodecSig)
	}

	var lines []string
	lines = append(lines, "#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:10")
	for i := 0; i < 12; i++ {
		lines = append(lines, "#EXTINF:6,", fmt.Sprintf("aaaa%012d.ts", i))
	}
	lines = append(lines, "#EXT-X-DISCONTINUITY", "#EXTINF:5,", "bbbb000000000001.ts", "#EXTINF:5,", "bbbb000000000002.ts", "#EXT-X-DISCONTINUITY")
	for i := 12; i < 24; i++ {
		lines = append(lines, "#EXTINF:6,", fmt.Sprintf("aaaa%012d.ts", i))
	}
	lines = append(lines, "#EXT-X-ENDLIST")

	probeFn := func(_ context.Context, segURL string) *TsSegmentSignature {
		if strings.Contains(segURL, "bbbb") {
			return &TsSegmentSignature{HasPTS: true, PTS: 0.5, CodecSig: "h264:42c01e"}
		}
		if strings.Contains(segURL, "aaaa000000000012") {
			return &TsSegmentSignature{HasPTS: true, PTS: 72.0, CodecSig: "h264:640028"}
		}
		return &TsSegmentSignature{HasPTS: true, PTS: 0.0, CodecSig: "h264:640028"}
	}

	res := StripM3u8AdsWithTsProbe(context.Background(), strings.Join(lines, "\n"), "https://cdn.example/vod/index.m3u8", probeFn, nil)
	if res.RemovedCount != 2 {
		t.Fatalf("expected TS probe to remove 2 midroll segments, got %d", res.RemovedCount)
	}
	if res.ProbeIncomplete {
		t.Fatalf("expected ProbeIncomplete=false when context completed")
	}
	if strings.Contains(res.Content, "bbbb") {
		t.Fatalf("midroll ad segments should be removed")
	}

	// 当文本规则未删片、TS 探测删出片段但过程中 context 已取消/超时时，必须标记 ProbeIncomplete=true
	var partialLines []string
	partialLines = append(partialLines, "#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:10")
	segName := func(i int) string {
		return fmt.Sprintf("%08x%08x.ts", (i+1)*7919, (i+1)*104729)
	}
	for i := 0; i < 8; i++ {
		partialLines = append(partialLines, "#EXTINF:6,", segName(i))
	}
	partialLines = append(partialLines, "#EXT-X-DISCONTINUITY", "#EXTINF:5,", "deadbeefcafebabe.ts", "#EXTINF:5,", "feedfacecafebabe.ts", "#EXT-X-DISCONTINUITY")
	for i := 8; i < 16; i++ {
		partialLines = append(partialLines, "#EXTINF:6,", segName(i))
	}
	partialLines = append(partialLines, "#EXT-X-DISCONTINUITY")
	for i := 16; i < 24; i++ {
		partialLines = append(partialLines, "#EXTINF:6,", segName(i))
	}
	partialLines = append(partialLines, "#EXT-X-ENDLIST")

	block2First := segName(8)
	block3First := segName(16)
	timeoutCtx, cancelTimeout := context.WithCancel(context.Background())
	partialTimeoutProbe := func(pCtx context.Context, segURL string) *TsSegmentSignature {
		if strings.Contains(segURL, "deadbeef") {
			cancelTimeout()
			return &TsSegmentSignature{HasPTS: true, PTS: 0.5, CodecSig: "h264:42c01e"}
		}
		if strings.Contains(segURL, block2First) {
			return &TsSegmentSignature{HasPTS: true, PTS: 48.0, CodecSig: "h264:640028"}
		}
		if strings.Contains(segURL, block3First) {
			return &TsSegmentSignature{HasPTS: true, PTS: 96.0, CodecSig: "h264:640028"}
		}
		return &TsSegmentSignature{HasPTS: true, PTS: 0.0, CodecSig: "h264:640028"}
	}
	partialRes := StripM3u8AdsWithTsProbe(timeoutCtx, strings.Join(partialLines, "\n"), "https://cdn.example/vod/index.m3u8", partialTimeoutProbe, nil)
	if partialRes.RemovedCount != 2 || !partialRes.ProbeIncomplete {
		t.Fatalf("expected ProbeIncomplete=true when probe context cancels after partial removal, got removed=%d incomplete=%v", partialRes.RemovedCount, partialRes.ProbeIncomplete)
	}
}

func TestHandlerClean_MasterMediaCacheAndErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var mediaHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/master.m3u8":
			_, _ = fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1200000\nsub/index.m3u8\n")
		case "/sub/index.m3u8":
			mediaHits.Add(1)
			var lines []string
			lines = append(lines, "#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:10")
			lines = append(lines, buildMainSegs(10, 0, 6, "seg")...)
			lines = append(lines, "#EXT-X-CUE-OUT:10", "#EXTINF:5,", "ad/01.ts", "#EXT-X-CUE-IN")
			lines = append(lines, buildMainSegs(10, 10, 6, "seg")...)
			lines = append(lines, "#EXT-X-ENDLIST")
			_, _ = fmt.Fprint(w, strings.Join(lines, "\n"))
		case "/not-m3u8":
			_, _ = fmt.Fprint(w, "plain text")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	svc := NewService(upstream.Client())
	hd := NewHandler(svc)
	r := gin.New()
	r.GET("/api/hls/clean", func(c *gin.Context) {
		if k := strings.TrimSpace(c.Query("key")); k != "" {
			c.Header("Cache-Control", "private, no-store")
			c.Set("provide_access", middleware.ProvideAccess{Mode: model.SubscriptionAccount, Key: k})
		}
		c.Next()
	}, hd.Clean)

	// 1. 无效地址返回 400
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/hls/clean?u=ftp://bad", nil)
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-http url, got %d", rec.Code)
	}

	// 2. Master playlist 重写并保留 key 参数
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/hls/clean?u="+upstream.URL+"/master.m3u8&key=sec123", nil)
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for master playlist, got %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/api/hls/clean?") || !strings.Contains(body, "key=sec123") || !strings.Contains(body, "sub%2Findex.m3u8") {
		t.Fatalf("unexpected rewritten master playlist:\n%s", body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("expected Cache-Control private, no-store when provideKey is present, got %q", got)
	}

	// 3. Media playlist 清洗 + 绝对化 + 缓存命中
	for i := 0; i < 2; i++ {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/api/hls/clean?u="+upstream.URL+"/sub/index.m3u8", nil)
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for media playlist, got %d", rec.Code)
		}
		if rec.Header().Get("X-AdFilter-Removed") != "1,5.0" {
			t.Fatalf("unexpected X-AdFilter-Removed header: %q", rec.Header().Get("X-AdFilter-Removed"))
		}
		if !strings.Contains(rec.Body.String(), upstream.URL+"/sub/seg0000.ts") || strings.Contains(rec.Body.String(), "ad/01.ts") {
			t.Fatalf("unexpected cleaned media playlist:\n%s", rec.Body.String())
		}
	}
	if mediaHits.Load() != 1 {
		t.Fatalf("expected cache hit on second call, upstream hits=%d", mediaHits.Load())
	}

	// 4. 非 M3U8 响应返回 502 以便客户端回退原地址
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/hls/clean?u="+upstream.URL+"/not-m3u8", nil)
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for non-m3u8 body, got %d", rec.Code)
	}
}

func TestHandlerClean_LiveNoCacheOversizeAndSingleflightDetach(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var liveHits atomic.Int32
	slowGate := make(chan struct{})
	slowStarted := make(chan struct{}, 2)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/live.m3u8":
			hit := liveHits.Add(1)
			_, _ = fmt.Fprintf(w, "#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:%d\n#EXTINF:6,\nseg%d.ts\n", hit, hit)
		case "/huge.m3u8":
			_, _ = fmt.Fprint(w, "#EXTM3U\n")
			_, _ = fmt.Fprint(w, strings.Repeat("#EXTINF:6,\nseg.ts\n", 300000))
		case "/slow.m3u8":
			slowStarted <- struct{}{}
			<-slowGate
			_, _ = fmt.Fprint(w, "#EXTM3U\n#EXTINF:6,\nslow.ts\n#EXT-X-ENDLIST\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	svc := NewService(upstream.Client())
	hd := NewHandler(svc)
	r := gin.New()
	r.GET("/api/hls/clean", func(c *gin.Context) {
		if k := strings.TrimSpace(c.Query("key")); k != "" {
			c.Header("Cache-Control", "private, no-store")
			c.Set("provide_access", middleware.ProvideAccess{Mode: model.SubscriptionAccount, Key: k})
		}
		c.Next()
	}, hd.Clean)

	// 1. 直播滑动窗口清单不进服务端缓存且返回 no-store
	for i := 1; i <= 2; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/hls/clean?u="+upstream.URL+"/live.m3u8", nil)
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for live playlist, got %d", rec.Code)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("expected Cache-Control: no-store for live playlist, got %q", rec.Header().Get("Cache-Control"))
		}
		wantSeg := fmt.Sprintf("%s/seg%d.ts", upstream.URL, i)
		if !strings.Contains(rec.Body.String(), wantSeg) {
			t.Fatalf("expected live playlist to refresh (%s), got:\n%s", wantSeg, rec.Body.String())
		}
	}

	// 2. 超过 4MB 的清单返回 502 而非静默截断
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/hls/clean?u="+upstream.URL+"/huge.m3u8", nil)
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for oversized playlist, got %d", rec.Code)
	}

	// 3. singleflight 首请求取消不影响合流的第二个请求
	ctx1, cancel1 := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var err1, err2 error
	var res2 cachedPlaylist

	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err1 = svc.fetchAndClean(ctx1, upstream.URL+"/slow.m3u8", "")
	}()

	select {
	case <-slowStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("slow upstream did not start")
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		res2, err2 = svc.fetchAndClean(context.Background(), upstream.URL+"/slow.m3u8", "")
	}()

	cancel1()
	close(slowGate)
	wg.Wait()

	if err2 != nil || !strings.Contains(res2.content, upstream.URL+"/slow.ts") {
		t.Fatalf("expected second singleflight caller to succeed despite first cancel, err1=%v err2=%v content=%q", err1, err2, res2.content)
	}
}

func TestHandlerClean_BrowserHeadersAndGzipPlaylist(t *testing.T) {
	gin.SetMode(gin.TestMode)

	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg0001.ts\n#EXT-X-ENDLIST\n"
	var gzipBuf bytes.Buffer
	gz := gzip.NewWriter(&gzipBuf)
	if _, err := gz.Write([]byte("\xef\xbb\xbf" + playlist)); err != nil {
		t.Fatalf("gzip write failed: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close failed: %v", err)
	}

	var seenUAs []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenUAs = append(seenUAs, r.Header.Get("User-Agent"))
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path == "/gzip-raw.m3u8" {
			// 部分源站未标注 Content-Encoding 但直接返回 gzip 载荷
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write(gzipBuf.Bytes())
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = w.Write(gzipBuf.Bytes())
	}))
	defer upstream.Close()

	svc := NewService(upstream.Client())
	hd := NewHandler(svc)
	r := gin.New()
	r.GET("/api/hls/clean", func(c *gin.Context) {
		if k := strings.TrimSpace(c.Query("key")); k != "" {
			c.Header("Cache-Control", "private, no-store")
			c.Set("provide_access", middleware.ProvideAccess{Mode: model.SubscriptionAccount, Key: k})
		}
		c.Next()
	}, hd.Clean)

	// 标准浏览器 UA 优先透传，播放器非浏览器 UA 回退默认浏览器 UA
	customBrowserUA := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Safari/537.36"
	for idx, tc := range []struct {
		path   string
		reqUA  string
		wantUA string
	}{
		{path: "/gzip.m3u8", reqUA: customBrowserUA, wantUA: customBrowserUA},
		{path: "/gzip-raw.m3u8", reqUA: "EcoHub-OHOS", wantUA: defaultBrowserUserAgent},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/hls/clean?u="+upstream.URL+tc.path, nil)
		req.Header.Set("User-Agent", tc.reqUA)
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d", tc.path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), upstream.URL+"/seg0001.ts") {
			t.Fatalf("expected absolutized segment for %s, got:\n%s", tc.path, rec.Body.String())
		}
		if seenUAs[idx] != tc.wantUA {
			t.Fatalf("unexpected upstream UA for %s: got %q want %q", tc.path, seenUAs[idx], tc.wantUA)
		}
	}
}

func TestDefaultHlsFilterClient_FollowsProxyModuleConfig(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.ProxyConfigRecord{}); err != nil {
		t.Fatal(err)
	}
	prevM, prevR := db.Mdb, db.Rdb
	db.Mdb, db.Rdb = gdb, nil
	t.Cleanup(func() { db.Mdb, db.Rdb = prevM, prevR })

	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		_, _ = fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg0001.ts\n#EXT-X-ENDLIST\n")
	}))
	defer proxySrv.Close()

	// 1. 模块关闭时走默认直连 Transport，不走代理
	if err := repobase.SaveProxyConfig(model.ProxyConfig{
		Enabled:  true,
		ProxyURL: proxySrv.URL,
		Modules:  model.ProxyModuleScope{Spider: true, HlsFilter: false},
	}); err != nil {
		t.Fatal(err)
	}
	if got := defaultHlsFilterClient().Transport; got != utils.GetOrCreateProxyTransport("") {
		t.Fatalf("expected direct shared transport when hlsFilter module is off")
	}

	// 2. 全局与 hlsFilter 模块均开启时，通过配置代理出站
	if err := repobase.SaveProxyConfig(model.ProxyConfig{
		Enabled:  true,
		ProxyURL: proxySrv.URL,
		Modules:  model.ProxyModuleScope{HlsFilter: true},
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewDefaultService()
	entry, err := svc.fetchAndClean(context.Background(), "http://vod.example.invalid/index.m3u8", "")
	if err != nil {
		t.Fatalf("expected fetchAndClean via proxy to succeed, got err=%v", err)
	}
	if proxyHits.Load() != 1 {
		t.Fatalf("expected 1 proxy hit, got %d", proxyHits.Load())
	}
	if !strings.Contains(entry.content, "http://vod.example.invalid/seg0001.ts") {
		t.Fatalf("unexpected cleaned playlist:\n%s", entry.content)
	}
}
