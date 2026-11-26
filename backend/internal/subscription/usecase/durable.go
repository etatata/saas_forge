package usecase

import (
	"context"
	"errors"
	"time"
)

// Repository is the semantic persistence boundary for subscription state.
// It keeps provider and SQL details outside subscription state transitions.
type Repository interface {
	Create(context.Context, StartInput) (Subscription, error)
	Get(context.Context, string) (Subscription, error)
	UpdateStatus(context.Context, string, string, time.Time) error
}

type StartInput struct {
	WorkspaceID, PlanKey, Provider, ProviderSubscriptionID, Status string
	PeriodEnd                                                      time.Time
}

type DurableService struct{ repository Repository }

func NewDurableService(repository Repository) (*DurableService, error) {
	if repository == nil {
		return nil, errors.New("subscription repository is required")
	}
	return &DurableService{repository: repository}, nil
}

func (s *DurableService) Start(ctx context.Context, input StartInput) (Subscription, error) {
	if s == nil || s.repository == nil {
		return Subscription{}, errors.New("subscription repository is required")
	}
	if input.WorkspaceID == "" || input.PlanKey == "" || input.Provider == "" || input.Status == "" {
		return Subscription{}, errors.New("subscription start fields are required")
	}
	return s.repository.Create(ctx, input)
}

func (s *DurableService) Reconcile(ctx context.Context, id, remoteStatus string, periodEnd time.Time) (Subscription, bool, error) {
	if s == nil || s.repository == nil {
		return Subscription{}, false, errors.New("subscription repository is required")
	}
	if id == "" || remoteStatus == "" {
		return Subscription{}, false, errors.New("subscription reconciliation fields are required")
	}
	current, err := s.repository.Get(ctx, id)
	if err != nil {
		return Subscription{}, false, err
	}
	updated, result, err := ReconcileSubscription(current, remoteStatus)
	if err != nil {
		return Subscription{}, false, err
	}
	if !periodEnd.IsZero() {
		updated.PeriodEnd = periodEnd
	}
	if !result.Changed && updated.PeriodEnd.Equal(current.PeriodEnd) {
		return updated, false, nil
	}
	if err := s.repository.UpdateStatus(ctx, id, updated.Status, updated.PeriodEnd); err != nil {
		return Subscription{}, false, err
	}
	return updated, true, nil
}

func (s *DurableService) ReconcileFromProvider(ctx context.Context, id string, provider SubscriptionProvider) (Subscription, bool, error) {
	if provider == nil || id == "" {
		return Subscription{}, false, errors.New("subscription provider and ID are required")
	}
	current, err := s.repository.Get(ctx, id)
	if err != nil {
		return Subscription{}, false, err
	}
	remoteStatus, err := provider.FetchSubscription(ctx, current.ProviderSubscriptionID)
	if err != nil {
		return Subscription{}, false, err
	}
	return s.Reconcile(ctx, id, remoteStatus, current.PeriodEnd)
}
