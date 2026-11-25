package usecase

import "testing"

func TestWebhookIsIdempotentAndCheckoutKeysAreStable(t *testing.T) {
	service := NewService()
	event := Webhook{Provider: "stripe", EventID: "evt-1", Payload: []byte(`{"type":"checkout.session.completed"}`)}
	if first, err := service.HandleWebhook(event); err != nil || !first {
		t.Fatalf("first webhook = %v, %v", first, err)
	}
	if second, err := service.HandleWebhook(event); err != nil || second {
		t.Fatalf("duplicate webhook = %v, %v", second, err)
	}
	order, err := service.CreateOrder(Checkout{WorkspaceID: "workspace-1", PlanKey: "pro", IdempotencyKey: "checkout-1"})
	if err != nil || order.IdempotencyKey != "checkout-1" {
		t.Fatalf("unexpected order: %#v, %v", order, err)
	}
	again, err := service.CreateOrder(Checkout{WorkspaceID: "workspace-1", PlanKey: "pro", IdempotencyKey: "checkout-1"})
	if err != nil || again.ID != order.ID {
		t.Fatalf("duplicate checkout was not idempotent: %#v, %v", again, err)
	}
}
