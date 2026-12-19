package model

import "testing"

func TestValidateProvideKey_RejectsPersonalPrefix(t *testing.T) {
	if _, err := ValidateProvideKey(true, "s_family123"); err == nil {
		t.Fatal("expected s_ prefix provide key to be rejected when private access is enabled")
	}
	if _, err := ValidateProvideKey(false, "s_family123"); err == nil {
		t.Fatal("expected s_ prefix provide key to be rejected even when private access is disabled")
	}
	got, err := ValidateProvideKey(true, "  shared-key-123  ")
	if err != nil || got != "shared-key-123" {
		t.Fatalf("expected valid shared key, got %q err=%v", got, err)
	}
}
