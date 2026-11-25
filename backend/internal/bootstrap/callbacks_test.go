package bootstrap

import (
	"context"
	"testing"
)

func TestPaymentCallbackRequiresProviderSecret(t *testing.T) {
	handler := newPaymentCallbackHandler(nil, "")
	if err := handler.Handle(context.Background(), "", "event-1", []byte(`{"id":"event-1"}`)); err == nil {
		t.Fatal("payment callback must reject an unconfigured provider secret")
	}
}
