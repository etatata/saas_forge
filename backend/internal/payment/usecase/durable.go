package usecase

import (
	"context"
	"errors"
)

type DurableService struct{ repository Repository }

func NewDurableService(repository Repository) (*DurableService, error) {
	if repository == nil {
		return nil, errors.New("payment repository is required")
	}
	return &DurableService{repository: repository}, nil
}

func (s *DurableService) CreateOrder(ctx context.Context, checkout OrderInput) (OrderRecord, error) {
	if s == nil || s.repository == nil {
		return OrderRecord{}, errors.New("payment repository is required")
	}
	if checkout.WorkspaceID == "" || checkout.Provider == "" || checkout.IdempotencyKey == "" || checkout.Currency == "" || checkout.AmountMinor < 0 {
		return OrderRecord{}, errors.New("payment checkout fields are required")
	}
	return s.repository.CreateOrder(ctx, checkout)
}

func (s *DurableService) HandleWebhook(ctx context.Context, event Webhook) (bool, error) {
	if s == nil || s.repository == nil {
		return false, errors.New("payment repository is required")
	}
	if event.Provider == "" || event.EventID == "" || len(event.Payload) == 0 {
		return false, errors.New("payment webhook fields are required")
	}
	return s.repository.RecordWebhook(ctx, WebhookInput{Provider: event.Provider, EventID: event.EventID, Payload: event.Payload})
}

func (s *DurableService) Complete(ctx context.Context, orderID, providerOrderID string) error {
	if s == nil || s.repository == nil {
		return errors.New("payment repository is required")
	}
	return s.repository.UpdateOrderStatus(ctx, orderID, "completed", providerOrderID)
}

func (s *DurableService) Refund(ctx context.Context, orderID string) error {
	if s == nil || s.repository == nil {
		return errors.New("payment repository is required")
	}
	return s.repository.UpdateOrderStatus(ctx, orderID, "refunded", "")
}

func (s *DurableService) Reconcile(ctx context.Context, providerName string, provider Provider) error {
	if s == nil || s.repository == nil || provider == nil || providerName == "" {
		return errors.New("payment reconciliation dependencies are required")
	}
	orders, err := s.repository.ListPending(ctx, providerName)
	if err != nil {
		return err
	}
	for _, order := range orders {
		status, providerOrderID, err := provider.FetchOrder(ctx, order.ID)
		if err != nil {
			return err
		}
		if status != "completed" && status != "refunded" {
			continue
		}
		if err := s.repository.UpdateOrderStatus(ctx, order.ID, status, providerOrderID); err != nil {
			return err
		}
	}
	return nil
}
