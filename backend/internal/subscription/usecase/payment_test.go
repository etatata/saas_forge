package usecase

import "testing"

func TestWebhookIsIdempotent(t *testing.T) {
	service := NewService()
	event := Webhook{Provider: "stripe", EventID: "evt_1", Type: "checkout.completed"}
	if err := service.HandleWebhook(event); err != nil {
		t.Fatal(err)
	}
	if err := service.HandleWebhook(event); err != ErrWebhookAlreadyProcessed {
		t.Fatalf("expected duplicate event error, got %v", err)
	}
}
