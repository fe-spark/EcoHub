package user

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSessionDisplay(t *testing.T) {
	for _, tc := range []struct {
		agent       string
		device      *clientDevice
		label, kind string
	}{
		{"Mozilla/5.0 (Windows NT 10.0) Chrome/131.0 Safari/537.36 Edg/131.0", nil, "Edge · Windows · 浏览器", "desktop"},
		{"Mozilla/5.0 (iPhone) Version/18.0 Mobile Safari/604.1", nil, "Safari · iOS · 浏览器", "phone"},
		{"Mozilla/5.0 (Android; wv) Chrome/123.0", nil, "Android 设备 · 客户端", ""},
		{"Unknown/1", nil, "未知设备 · 未知客户端", ""},
		{"client/AndroidTV", nil, "Android TV 设备 · 客户端", "tv"},
		{"Chrome/131.0", &clientDevice{"phone", "Android", "OPPO PHZ110"}, "OPPO PHZ110 · Android · 客户端", "phone"},
		{"", &clientDevice{"tv", "Android TV", "box\nname"}, "Android TV 设备 · 客户端", "tv"},
		{"", &clientDevice{"tablet", "iPadOS", strings.Repeat("x", 49)}, "iPadOS 设备 · 客户端", "tablet"},
	} {
		got := readSessionLabel(sessionLabel(tc.agent, tc.device))
		if got.Label != tc.label || got.DeviceType != tc.kind {
			t.Errorf("%q: %+v", tc.agent, got)
		}
		b, err := json.Marshal(viewerDevice{sessionDisplay: got})
		if err != nil || !strings.Contains(string(b), `"label":"`+tc.label+`"`) {
			t.Fatal(string(b), err)
		}
	}
	if readSessionLabel("Chrome · Windows").Label != "Chrome · Windows" {
		t.Fatal("legacy label lost")
	}
}

func TestMailboxKeyboardVariants(t *testing.T) {
	for _, raw := range []string{"１２３４５６＠ＱＱ。ｃｏｍ", "123456@qq．com\u200b", " 123456＠qq｡com "} {
		if got, err := normalizeEmail(raw); err != nil || got != "123456@qq.com" {
			t.Fatalf("%q: %q %v", raw, got, err)
		}
	}
	for _, raw := range []string{"test＠＠example.com", "a b＠qq.com", "a＠qq。"} {
		if _, err := normalizeEmail(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
