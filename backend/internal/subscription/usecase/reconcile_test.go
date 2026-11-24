package usecase

import "testing"

func TestSubscriptionReconciliationDetectsProviderDrift(t *testing.T) {
	current, result, err := ReconcileSubscription(Subscription{Status: "active"}, "past_due")
	if err != nil || !result.Changed || current.Status != "past_due" {
		t.Fatalf("unexpected reconciliation: %#v, %#v, %v", current, result, err)
	}
}
