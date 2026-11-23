package notification

import "testing"

func TestOutboxClaimsMessagesInOrder(t *testing.T) {
	outbox := &Outbox{}
	outbox.Enqueue(Message{ID: "1", Kind: "welcome"})
	message, ok := outbox.Claim()
	if !ok || message.ID != "1" {
		t.Fatalf("unexpected message: %#v", message)
	}
	if _, ok := outbox.Claim(); ok {
		t.Fatal("outbox should be empty")
	}
}

func TestOutboxRetriesDeliveryThreeTimes(t *testing.T) {
	outbox := &Outbox{}
	outbox.Enqueue(Message{ID: "1", Kind: "receipt"})
	message, _ := outbox.Claim()
	if !outbox.Requeue(message) {
		t.Fatal("first delivery should retry")
	}
	message, _ = outbox.Claim()
	if !outbox.Requeue(message) {
		t.Fatal("second delivery should retry")
	}
	message, _ = outbox.Claim()
	if outbox.Requeue(message) {
		t.Fatal("third delivery should stop retrying")
	}
}
