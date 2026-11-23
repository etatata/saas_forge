package usecase

import "testing"

func TestOneTimeOrderCompletesAndRefunds(t *testing.T) {
	order := Order{ID: "order-1", PlanKey: "credits-100", Status: "pending", AmountMinor: 1000}
	if err := order.Complete("stripe_pi_1"); err != nil {
		t.Fatal(err)
	}
	if err := order.Refund(); err != nil {
		t.Fatal(err)
	}
	if order.Status != "refunded" {
		t.Fatalf("status = %s", order.Status)
	}
}
