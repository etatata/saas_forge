package usecase

import (
	"context"
	"testing"
)

func TestDurableServiceUsesPaymentRepositoryForCheckoutAndRefund(t *testing.T) {
	repository := &paymentRepositoryDouble{}
	service, err := NewDurableService(repository)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateOrder(context.Background(), OrderInput{WorkspaceID: "workspace-1", PlanID: "plan-1", Provider: "stripe", IdempotencyKey: "checkout-1", AmountMinor: 100, Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if err := service.Refund(context.Background(), "order-1"); err != nil {
		t.Fatal(err)
	}
	if repository.status != "refunded" {
		t.Fatalf("status = %q", repository.status)
	}
}

type paymentRepositoryDouble struct{ status string }

func (p *paymentRepositoryDouble) CreateOrder(context.Context, OrderInput) (OrderRecord, error) {
	return OrderRecord{ID: "order-1"}, nil
}
func (p *paymentRepositoryDouble) RecordWebhook(context.Context, WebhookInput) (bool, error) {
	return true, nil
}
func (p *paymentRepositoryDouble) MarkWebhookProcessed(context.Context, string, string) error {
	return nil
}
func (p *paymentRepositoryDouble) UpdateOrderStatus(_ context.Context, _, status, _ string) error {
	p.status = status
	return nil
}

var _ Repository = (*paymentRepositoryDouble)(nil)
