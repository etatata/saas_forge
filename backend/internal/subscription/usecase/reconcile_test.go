package usecase

import "testing"

func TestSubscriptionReconciliationDetectsProviderDrift(t *testing.T) {
	current, result, err := ReconcileSubscription(Subscription{Status: "active"}, "past_due")
	if err != nil || !result.Changed || current.Status != "past_due" {
		t.Fatalf("unexpected reconciliation: %#v, %#v, %v", current, result, err)
	}
}

func TestSubscriptionReconciliationRejectsUnknownStatus(t *testing.T) {
	if _, _, err := ReconcileSubscription(Subscription{Status: "active"}, "provider_unknown"); err == nil {
		t.Fatal("unknown provider status should be rejected")
	}
}

func TestSubscriptionReconciliationRejectsTerminalStateRegression(t *testing.T) {
	if _, _, err := ReconcileSubscription(Subscription{Status: "canceled"}, "active"); err == nil {
		t.Fatal("canceled subscription should not regress to active")
	}
}
