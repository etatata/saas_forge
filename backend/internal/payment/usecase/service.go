// Package usecase owns payment orders and provider webhook idempotency.
package usecase

import (
	"context"
	"errors"
	"sync"

	"saasforge.local/backend/internal/kernel"
)

type Repository interface {
	CreateOrder(context.Context, OrderInput) (OrderRecord, error)
	RecordWebhook(context.Context, WebhookInput) (bool, error)
	MarkWebhookProcessed(context.Context, string, string) error
	UpdateOrderStatus(context.Context, string, string, string) error
	ListPending(context.Context, string) ([]OrderRecord, error)
}

type Provider interface {
	FetchOrder(context.Context, string) (string, string, error)
}

type OrderInput struct {
	WorkspaceID    string `json:"workspace_id"`
	PlanID         string `json:"plan_id"`
	Provider       string `json:"provider"`
	IdempotencyKey string `json:"idempotency_key"`
	Currency       string `json:"currency"`
	AmountMinor    int64  `json:"amount_minor"`
}

type OrderRecord struct {
	ID, WorkspaceID, PlanID, Provider, Status, Currency string
	AmountMinor                                         int64
}

type WebhookInput struct {
	Provider, EventID string
	Payload           []byte
}

type Checkout struct {
	WorkspaceID    string
	PlanKey        string
	IdempotencyKey string
}

type Order struct {
	ID             string
	WorkspaceID    string
	PlanKey        string
	Provider       string
	ProviderOrder  string
	Status         string
	IdempotencyKey string
}

type Webhook struct {
	Provider string
	EventID  string
	Payload  []byte
}

type Service struct {
	mu       sync.Mutex
	orders   map[string]Order
	webhooks map[string]struct{}
}

func NewService() *Service {
	return &Service{orders: map[string]Order{}, webhooks: map[string]struct{}{}}
}

func (s *Service) CreateOrder(checkout Checkout) (Order, error) {
	if s == nil || checkout.WorkspaceID == "" || checkout.PlanKey == "" || checkout.IdempotencyKey == "" {
		return Order{}, errors.New("payment checkout fields are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.orders[checkout.IdempotencyKey]; ok {
		return existing, nil
	}
	order := Order{ID: kernel.NewID(), WorkspaceID: checkout.WorkspaceID, PlanKey: checkout.PlanKey, Status: "pending", IdempotencyKey: checkout.IdempotencyKey}
	s.orders[checkout.IdempotencyKey] = order
	return order, nil
}

func (s *Service) HandleWebhook(event Webhook) (bool, error) {
	if s == nil || event.Provider == "" || event.EventID == "" || len(event.Payload) == 0 {
		return false, errors.New("payment webhook fields are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := event.Provider + ":" + event.EventID
	if _, exists := s.webhooks[key]; exists {
		return false, nil
	}
	s.webhooks[key] = struct{}{}
	return true, nil
}

func (o *Order) Complete(providerOrder string) error {
	if o == nil || o.Status != "pending" || providerOrder == "" {
		return errors.New("payment order cannot be completed")
	}
	o.Status, o.ProviderOrder = "completed", providerOrder
	return nil
}

func (o *Order) Refund() error {
	if o == nil || o.Status != "completed" {
		return errors.New("only completed payment orders can be refunded")
	}
	o.Status = "refunded"
	return nil
}
