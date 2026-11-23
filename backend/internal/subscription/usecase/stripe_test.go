package usecase

import (
	"strings"
	"testing"
)

func TestStripeGatewayCreatesCheckoutURL(t *testing.T) {
	url, err := (StripeGateway{}).CreateCheckoutURL("pro", "https://app/success", "https://app/cancel")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(url, "plan=pro") {
		t.Fatalf("unexpected checkout url: %s", url)
	}
}
