package usecase

import (
	"context"
	"testing"
	"time"
)

func TestDurableServiceReconcilesSubscriptionThroughSemanticRepository(t *testing.T) {
	repo := &subscriptionRepositoryStub{current: Subscription{ID: "sub-1", WorkspaceID: "workspace-1", PlanKey: "pro", Status: "active"}}
	service, err := NewDurableService(repo)
	if err != nil {
		t.Fatal(err)
	}
	periodEnd := time.Now().UTC().Add(24 * time.Hour)
	result, changed, err := service.Reconcile(context.Background(), "sub-1", "past_due", periodEnd)
	if err != nil {
		t.Fatal(err)
	}
	if !changed || result.Status != "past_due" || !result.PeriodEnd.Equal(periodEnd) {
		t.Fatalf("unexpected reconciliation result: %#v changed=%v", result, changed)
	}
	if repo.updatedID != "sub-1" || repo.updatedStatus != "past_due" {
		t.Fatalf("semantic repository was not updated: %#v", repo)
	}
}

func TestDurableServiceReconcilesFromProviderThroughRepository(t *testing.T) {
	repo := &subscriptionRepositoryStub{current: Subscription{ID: "sub-1", Status: "active"}}
	service, err := NewDurableService(repo)
	if err != nil {
		t.Fatal(err)
	}
	result, changed, err := service.ReconcileFromProvider(context.Background(), "sub-1", subscriptionProviderStub{status: "past_due"})
	if err != nil || !changed || result.Status != "past_due" || repo.updatedStatus != "past_due" {
		t.Fatalf("unexpected provider reconciliation: result=%#v changed=%v repo=%#v err=%v", result, changed, repo, err)
	}
}

type subscriptionRepositoryStub struct {
	current       Subscription
	updatedID     string
	updatedStatus string
	updatedEnd    time.Time
}

func (r *subscriptionRepositoryStub) Create(context.Context, StartInput) (Subscription, error) {
	return r.current, nil
}

func (r *subscriptionRepositoryStub) Get(context.Context, string) (Subscription, error) {
	return r.current, nil
}

func (r *subscriptionRepositoryStub) UpdateStatus(_ context.Context, id, status string, periodEnd time.Time) error {
	r.updatedID, r.updatedStatus, r.updatedEnd = id, status, periodEnd
	return nil
}
