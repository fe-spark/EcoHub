package utils

import (
	"net/http"
	"testing"
)

func TestGetOrCreateProxyTransportHTTP(t *testing.T) {
	tr := GetOrCreateProxyTransport("http://127.0.0.1:7890")
	if tr == sharedTransport {
		t.Fatal("http proxy reused the direct transport")
	}
	if tr.Proxy == nil {
		t.Fatal("http proxy transport has no Proxy")
	}
	if tr.DialContext == nil || tr.TLSHandshakeTimeout <= 0 {
		t.Fatal("http proxy transport should configure dial and TLS handshake timeouts")
	}
	req, err := http.NewRequest(http.MethodGet, "https://example.com/vod", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tr.Proxy(req)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Host != "127.0.0.1:7890" {
		t.Fatalf("proxy url = %v", got)
	}
}

func TestGetOrCreateProxyTransportSOCKS5(t *testing.T) {
	tr := GetOrCreateProxyTransport("socks5://user:pass@127.0.0.1:1080")
	if tr == sharedTransport {
		t.Fatal("socks5 proxy reused the direct transport")
	}
	if tr.Proxy != nil {
		t.Fatal("socks5 must not use HTTP CONNECT Proxy")
	}
	if tr.DialContext == nil {
		t.Fatal("socks5 transport has no dialer")
	}
}

func TestGetOrCreateProxyTransportRejectsUnknownScheme(t *testing.T) {
	tr := GetOrCreateProxyTransport("ftp://127.0.0.1:21")
	if tr == sharedTransport {
		t.Fatal("invalid proxy fell back to a direct connection")
	}
	_, err := tr.DialContext(t.Context(), "tcp", "example.com:443")
	if err == nil {
		t.Fatal("expected dial error for unsupported proxy scheme")
	}
	proxyTransportsMu.RLock()
	_, cached := proxyTransports["ftp://127.0.0.1:21"]
	proxyTransportsMu.RUnlock()
	if cached {
		t.Fatal("failed proxy transport must not be cached")
	}
}

func TestResetProxyTransportsClearsPool(t *testing.T) {
	_ = GetOrCreateProxyTransport("http://127.0.0.1:17890")
	ResetProxyTransports()
	proxyTransportsMu.RLock()
	n := len(proxyTransports)
	proxyTransportsMu.RUnlock()
	if n != 0 {
		t.Fatalf("expected proxyTransports to be cleared, got %d", n)
	}
}

func TestApiGet_NilRequestSafe(t *testing.T) {
	ApiGet(nil)
}

func TestApiGet_InvalidProxyWithSkipTLSVerifyNotCached(t *testing.T) {
	ResetProxyTransports()
	r := &RequestInfo{
		Uri:           "https://127.0.0.1:1",
		ProxyURL:      "ftp://127.0.0.1:21",
		SkipTLSVerify: true,
	}
	ApiGet(r)
	if r.Err == "" {
		t.Fatal("expected error for invalid proxy scheme")
	}
	proxyInsecureTransportsMu.RLock()
	_, cached := proxyInsecureTransports["ftp://127.0.0.1:21"]
	proxyInsecureTransportsMu.RUnlock()
	if cached {
		t.Fatal("failed proxy transport must not be cached in proxyInsecureTransports")
	}
}

func TestGetOrCreateDirectOrProxyTransport_AllowsDirectWithoutEnvProxy(t *testing.T) {
	tr := GetOrCreateDirectOrProxyTransport("")
	if tr == nil || tr == sharedTransport {
		t.Fatal("direct transport must be distinct from sharedTransport")
	}
	if tr.Proxy != nil {
		t.Fatal("direct transport must not read proxy from env")
	}
	proxyTr := GetOrCreateDirectOrProxyTransport("http://127.0.0.1:7890")
	if proxyTr == tr || proxyTr.Proxy == nil {
		t.Fatal("proxy mode should return a proxy transport")
	}
}

func TestMetadataBlockingHelpers(t *testing.T) {
	for _, blocked := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://0.0.0.0:3000",
		"http://metadata.google.internal/computeMetadata/v1/",
	} {
		if !IsBlockedMetadataURL(blocked) {
			t.Fatalf("expected %s blocked", blocked)
		}
	}
	for _, allowed := range []string{
		"http://127.0.0.1:8080/m3u",
		"http://10.0.0.5:3000",
		"http://iptv-api:8080/m3u",
	} {
		if IsBlockedMetadataURL(allowed) {
			t.Fatalf("expected %s allowed", allowed)
		}
	}
	if err := allowPrivateExceptMetadataDialControl("tcp", "169.254.169.254:80", nil); err == nil {
		t.Fatal("expected dial control to block metadata IP")
	}
	if err := allowPrivateExceptMetadataDialControl("tcp", "127.0.0.1:8080", nil); err != nil {
		t.Fatalf("expected dial control to allow loopback, got %v", err)
	}
}
