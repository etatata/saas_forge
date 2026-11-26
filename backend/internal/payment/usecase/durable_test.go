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

func TestDurableServiceReconcilesPendingOrdersThroughProvider(t *testing.T) {
	repository := &paymentRepositoryDouble{pending: []OrderRecord{{ID: "order-1", Provider: "stripe", Status: "pending"}}}
	service, err := NewDurableService(repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Reconcile(context.Background(), "stripe", paymentProviderDouble{status: "completed", orderID: "provider-1"}); err != nil {
		t.Fatal(err)
	}
	if repository.status != "completed" || repository.providerOrder != "provider-1" {
		t.Fatalf("unexpected reconciliation %#v", repository)
	}
}

type paymentRepositoryDouble struct {
	status, providerOrder string
	pending               []OrderRecord
}

func (p *paymentRepositoryDouble) CreateOrder(context.Context, OrderInput) (OrderRecord, error) {
	return OrderRecord{ID: "order-1"}, nil
}
func (p *paymentRepositoryDouble) RecordWebhook(context.Context, WebhookInput) (bool, error) {
	return true, nil
}
func (p *paymentRepositoryDouble) MarkWebhookProcessed(context.Context, string, string) error {
	return nil
}
func (p *paymentRepositoryDouble) ListPending(context.Context, string) ([]OrderRecord, error) {
	return p.pending, nil
}
func (p *paymentRepositoryDouble) UpdateOrderStatus(_ context.Context, _, status, providerOrder string) error {
	p.status, p.providerOrder = status, providerOrder
	return nil
}

type paymentProviderDouble struct{ status, orderID string }

func (p paymentProviderDouble) FetchOrder(context.Context, string) (string, string, error) {
	return p.status, p.orderID, nil
}

var _ Repository = (*paymentRepositoryDouble)(nil)
