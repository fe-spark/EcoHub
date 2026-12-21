package model

import "testing"

func TestSubscriptionMode_Resolution(t *testing.T) {
	if got := (BasicConfig{}).SubscriptionMode(); got != SubscriptionLegacy {
		t.Fatalf("expected legacy by default, got %q", got)
	}
	if got := (BasicConfig{SubscriptionsRequireAccount: true}).SubscriptionMode(); got != SubscriptionAccount {
		t.Fatalf("expected account, got %q", got)
	}
	if got := (BasicConfig{SubscriptionsDisabled: true, SubscriptionsRequireAccount: true}).SubscriptionMode(); got != SubscriptionDisabled {
		t.Fatalf("expected disabled precedence, got %q", got)
	}
	if got, err := (AccessConfig{SubscriptionMode: SubscriptionAccount}).ResolveSubscriptionMode(); err != nil || got != SubscriptionAccount {
		t.Fatalf("expected account mode, got %q err=%v", got, err)
	}
	if _, err := (AccessConfig{SubscriptionMode: "invalid"}).ResolveSubscriptionMode(); err == nil {
		t.Fatal("expected invalid subscription mode error")
	}
}
