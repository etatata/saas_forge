package usecase

import "testing"

func TestSubscriptionStartIsIdempotentAndSupportsTrial(t *testing.T) {
	service := NewService()
	plan := Plan{Key: "pro", Kind: "subscription", TrialDays: 14}
	first, err := service.StartSubscription("w1", plan, "sub-1")
	if err != nil || first.Status != "trialing" {
		t.Fatalf("unexpected subscription: %#v, %v", first, err)
	}
	second, err := service.StartSubscription("w1", plan, "sub-1")
	if err != nil || second != first {
		t.Fatalf("idempotency failed: %#v, %v", second, err)
	}
}
