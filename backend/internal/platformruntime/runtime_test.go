package platformruntime

import (
	"context"
	"errors"
	"testing"

	"saasforge.local/backend/internal/notification"
)

func TestDeliverEmailRecordsSuccessAfterSending(t *testing.T) {
	outbox := &fakeNotificationOutbox{message: notification.Message{ID: "message-1", Kind: "welcome", Locale: "zh-CN", Recipient: "owner@example.test"}}
	var sent notification.Message
	err := deliverEmail(context.Background(), outbox, func(_ context.Context, message notification.Message) error {
		sent = message
		return nil
	}, "message-1")
	if err != nil {
		t.Fatal(err)
	}
	if sent.ID != "message-1" || sent.Subject != "欢迎加入 SaaSForge" || sent.Body == "" || outbox.deliveryErr != "" {
		t.Fatalf("email was not delivered and acknowledged: sent=%#v err=%q", sent, outbox.deliveryErr)
	}
}

func TestDeliverEmailRecordsRetryableFailure(t *testing.T) {
	outbox := &fakeNotificationOutbox{message: notification.Message{ID: "message-1", Kind: "welcome", Locale: "zh-CN", Recipient: "owner@example.test"}}
	wantErr := errors.New("mail relay unavailable")
	err := deliverEmail(context.Background(), outbox, func(context.Context, notification.Message) error { return wantErr }, "message-1")
	if !errors.Is(err, wantErr) || outbox.deliveryErr != wantErr.Error() {
		t.Fatalf("delivery failure was not recorded: err=%v recorded=%q", err, outbox.deliveryErr)
	}
}

type fakeNotificationOutbox struct {
	message     notification.Message
	deliveryErr string
}

func (f *fakeNotificationOutbox) Get(context.Context, string) (notification.Message, error) {
	return f.message, nil
}

func (f *fakeNotificationOutbox) RecordDelivery(_ context.Context, _ string, deliveryErr string) error {
	f.deliveryErr = deliveryErr
	return nil
}
