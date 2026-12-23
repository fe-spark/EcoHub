package mediaproxy

import (
	"strings"
	"testing"

	"server/internal/model"
)

func TestWrapMediaURL(t *testing.T) {
	// 确保测试隔离
	UpdateMediaProxyMemoryCache(model.MediaProxyConfig{Enabled: true})
	defer InvalidateMediaProxyMemoryCache()

	t.Run("wrap public remote image url with default photon cdn", func(t *testing.T) {
		raw := "https://ddmf.net/upload/vod/20260912-1/fa7791be8d2ab1ac1e604a5cc9a8de6e.png"
		got := WrapMediaURL(raw)
		if !strings.HasPrefix(got, "https://i") || !strings.Contains(got, ".wp.com/ddmf.net/upload/vod/20260912-1/fa7791be8d2ab1ac1e604a5cc9a8de6e.png") {
			t.Errorf("unexpected wrapped url: %s", got)
		}
	})

	t.Run("wrap with custom proxy template", func(t *testing.T) {
		UpdateMediaProxyMemoryCache(model.MediaProxyConfig{
			Enabled:  true,
			Template: "https://my-worker.workers.dev/{url}",
		})
		defer UpdateMediaProxyMemoryCache(model.MediaProxyConfig{Enabled: true})

		raw := "https://ddmf.net/upload/vod/test.png"
		got := WrapMediaURL(raw)
		expected := "https://my-worker.workers.dev/ddmf.net/upload/vod/test.png"
		if got != expected {
			t.Errorf("expected %q, got %q", expected, got)
		}
	})

	t.Run("disabled proxy returns original url", func(t *testing.T) {
		UpdateMediaProxyMemoryCache(model.MediaProxyConfig{Enabled: false})
		defer UpdateMediaProxyMemoryCache(model.MediaProxyConfig{Enabled: true})

		raw := "https://ddmf.net/upload/vod/test.png"
		if got := WrapMediaURL(raw); got != raw {
			t.Errorf("expected original url %q, got %q", raw, got)
		}
	})

	t.Run("private LAN hosts are not proxied", func(t *testing.T) {
		lanURLs := []string{
			"http://192.168.1.100:8080/pic.jpg",
			"http://10.0.0.1/pic.jpg",
			"http://127.0.0.1:8080/pic.jpg",
			"http://localhost:8080/pic.jpg",
			"http://172.20.10.5:8080/pic.jpg",
		}
		for _, u := range lanURLs {
			if got := WrapMediaURL(u); got != u {
				t.Errorf("private IP should not be proxied: %s -> %s", u, got)
			}
		}
	})

	t.Run("relative path, data uri and empty paths are preserved", func(t *testing.T) {
		if got := WrapMediaURL(""); got != "" {
			t.Errorf("expected empty string, got %q", got)
		}
		if got := WrapMediaURL("   "); got != "" {
			t.Errorf("expected empty string, got %q", got)
		}
		rel := "/api/upload/pic/123.jpg"
		if got := WrapMediaURL(rel); got != rel {
			t.Errorf("expected relative path unchanged, got %q", got)
		}
		dataURI := "data:image/svg+xml;base64,abc"
		if got := WrapMediaURL(dataURI); got != dataURI {
			t.Errorf("expected data uri unchanged, got %q", got)
		}
	})

	t.Run("wrap composite models", func(t *testing.T) {
		info := model.MovieBasicInfo{
			Picture:      "https://ddmf.net/a.jpg",
			PictureSlide: "https://ddmf.net/b.jpg",
		}
		WrapMovieBasicInfo(&info)
		if !strings.Contains(info.Picture, ".wp.com/ddmf.net/a.jpg") {
			t.Errorf("expected wrapped picture, got %s", info.Picture)
		}
		if !strings.Contains(info.PictureSlide, ".wp.com/ddmf.net/b.jpg") {
			t.Errorf("expected wrapped slide, got %s", info.PictureSlide)
		}

		banners := model.Banners{
			{Poster: "https://ddmf.net/p.jpg", Picture: "https://ddmf.net/c.jpg"},
		}
		wrappedBanners := WrapBanners(banners)
		if !strings.Contains(wrappedBanners[0].Poster, ".wp.com/ddmf.net/p.jpg") {
			t.Errorf("expected wrapped banner poster, got %s", wrappedBanners[0].Poster)
		}
	})

	t.Run("defensive copy prevents server data and memory pollution", func(t *testing.T) {
		origURL := "https://ddmf.net/original_poster.jpg"
		origList := []model.MovieBasicInfo{
			{Id: 100, Picture: origURL},
		}

		wrapped := WrapMovieBasicInfos(origList)
		if !strings.Contains(wrapped[0].Picture, ".wp.com/ddmf.net/original_poster.jpg") {
			t.Errorf("wrapped output must have cdn proxy url, got %s", wrapped[0].Picture)
		}
		// 严苛验证：原始输入切片与服务端底层数据未被原地篡改
		if origList[0].Picture != origURL {
			t.Fatalf("CRITICAL: original input slice was mutated in-place! expected %q, got %q", origURL, origList[0].Picture)
		}

		origBanners := model.Banners{
			{Id: "1", Poster: origURL},
		}
		wrappedB := WrapBanners(origBanners)
		if !strings.Contains(wrappedB[0].Poster, ".wp.com/") {
			t.Errorf("wrapped banner must have cdn proxy url, got %s", wrappedB[0].Poster)
		}
		if origBanners[0].Poster != origURL {
			t.Fatalf("CRITICAL: original banners slice was mutated in-place! expected %q, got %q", origURL, origBanners[0].Poster)
		}
	})

	t.Run("validate media proxy config", func(t *testing.T) {
		// Valid cases
		if err := ValidateMediaProxyConfig(model.MediaProxyConfig{Enabled: true, Template: ""}); err != nil {
			t.Errorf("empty template should be valid: %v", err)
		}
		if err := ValidateMediaProxyConfig(model.MediaProxyConfig{Enabled: true, Template: "https://wsrv.nl/?url={url}"}); err != nil {
			t.Errorf("https template with {url} should be valid: %v", err)
		}
		if err := ValidateMediaProxyConfig(model.MediaProxyConfig{Enabled: true, Template: "http://my-proxy.com/{hash}/{url}"}); err != nil {
			t.Errorf("http template with {url} should be valid: %v", err)
		}

		// Invalid cases
		if err := ValidateMediaProxyConfig(model.MediaProxyConfig{Enabled: true, Template: "https://wsrv.nl/?url=abc"}); err == nil {
			t.Errorf("template without {url} should fail")
		}
		if err := ValidateMediaProxyConfig(model.MediaProxyConfig{Enabled: true, Template: "ftp://wsrv.nl/{url}"}); err == nil {
			t.Errorf("ftp template should fail")
		}
		if err := ValidateMediaProxyConfig(model.MediaProxyConfig{Enabled: true, Template: "/relative/{url}"}); err == nil {
			t.Errorf("relative template should fail")
		}
	})

	t.Run("runtime site url exclusion without database io", func(t *testing.T) {
		UpdateMediaProxyRuntime(model.MediaProxyConfig{
			Enabled:  true,
			Template: "https://wsrv.nl/?url={url}",
		}, "https://mysite.example.com")

		// 本站图片不走反代
		localPic := "https://mysite.example.com/upload/pic/1.jpg"
		if got := WrapMediaURL(localPic); got != localPic {
			t.Errorf("expected local picture unproxied %q, got %q", localPic, got)
		}

		// 外站图片走反代
		remotePic := "https://ddmf.net/upload/pic/1.jpg"
		if got := WrapMediaURL(remotePic); !strings.HasPrefix(got, "https://wsrv.nl/?url=") {
			t.Errorf("expected remote picture proxied, got %q", got)
		}

		// 前缀混淆域名与 userinfo URL 不可命中同源白名单
		spoofPic := "https://mysite.example.com.evil.com/upload/pic/1.jpg"
		if got := WrapMediaURL(spoofPic); !strings.HasPrefix(got, "https://wsrv.nl/?url=") {
			t.Errorf("expected spoof host proxied, got %q", got)
		}
		userInfoPic := "https://mysite.example.com@evil.com/upload/pic/1.jpg"
		if got := WrapMediaURL(userInfoPic); got != "" && !strings.HasPrefix(got, "https://wsrv.nl/?url=") {
			t.Errorf("expected userinfo host proxied or rejected, got %q", got)
		}
		if got := WrapMediaURL("http://[100.64.0.1]/a.jpg"); got != "http://[100.64.0.1]/a.jpg" {
			t.Errorf("expected cgnat url unproxied, got %q", got)
		}
	})

	t.Run("default wp.com proxy skips non-standard ports and normalizes standard ports", func(t *testing.T) {
		UpdateMediaProxyMemoryCache(model.MediaProxyConfig{Enabled: true})

		// 非标准端口及带 userinfo 的地址保留原图地址（wp.com 仅支持无认证的 80/443）
		nonStdURLs := []string{
			"https://images.example.test:8443/logo.png",
			"http://images.example.test:8080/logo.png",
			"https://images.example.test:80/logo.png",
			"http://images.example.test:443/logo.png",
			"//images.example.test:8443/logo.png",
			"https://user:pass@images.example.test:443/logo.png",
			"https://user:pass@images.example.test/logo.png",
		}
		for _, u := range nonStdURLs {
			if got := WrapMediaURL(u); got != u {
				t.Errorf("expected non-standard port url unproxied: %q -> %q", u, got)
			}
		}

		// 显式标准端口（http:80 / https:443）去除端口后继续走默认代理
		gotHTTPS := WrapMediaURL("https://images.example.test:443/logo.png")
		if !strings.HasPrefix(gotHTTPS, "https://i") || !strings.HasSuffix(gotHTTPS, ".wp.com/images.example.test/logo.png") {
			t.Errorf("expected https:443 normalized for wp.com, got %q", gotHTTPS)
		}
		gotHTTP := WrapMediaURL("http://images.example.test:80/logo.png")
		if !strings.HasPrefix(gotHTTP, "https://i") || !strings.HasSuffix(gotHTTP, ".wp.com/images.example.test/logo.png") {
			t.Errorf("expected http:80 normalized for wp.com, got %q", gotHTTP)
		}

		// 自定义反代模板不受 wp.com 端口限制
		UpdateMediaProxyMemoryCache(model.MediaProxyConfig{
			Enabled:  true,
			Template: "https://my-proxy.example.com/{url}",
		})
		gotCustom := WrapMediaURL("https://images.example.test:8443/logo.png")
		wantCustom := "https://my-proxy.example.com/images.example.test:8443/logo.png"
		if gotCustom != wantCustom {
			t.Errorf("expected custom template to keep non-standard port: got %q, want %q", gotCustom, wantCustom)
		}
	})
}
