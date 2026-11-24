package usecase

import (
	"context"
	"testing"
)

type subscriptionProviderStub struct{ status string }

func (s subscriptionProviderStub) FetchSubscription(context.Context, string) (string, error) {
	return s.status, nil
}

func TestReconcileFromProviderUsesRemoteStatus(t *testing.T) {
	current, result, err := ReconcileFromProvider(context.Background(), Subscription{Status: "active"}, "sub-1", subscriptionProviderStub{status: "canceled"})
	if err != nil || !result.Changed || current.Status != "canceled" {
		t.Fatalf("unexpected reconciliation: %#v, %#v, %v", current, result, err)
	}
}
