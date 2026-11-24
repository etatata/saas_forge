package usecase

import "testing"

func TestCheckoutValidationRequiresAmountCurrencyAndIdempotency(t *testing.T) {
	if err := ValidateCheckout(CheckoutRequest{PlanKey: "pro", Currency: "usd", AmountMinor: 100, IdempotencyKey: "checkout-1"}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCheckout(CheckoutRequest{PlanKey: "pro"}); err == nil {
		t.Fatal("invalid checkout accepted")
	}
}
