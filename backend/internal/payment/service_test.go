package payment

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeProvider struct {
	n   Notification
	err error
}

func (p fakeProvider) Query(context.Context, string) (Notification, error) { return p.n, p.err }

func testPrice() PackagePrice {
	return PackagePrice{PackageCode: "starter", Version: 3, Currency: CNY, AmountMinor: 9900, Credits: 1000, ValidUntil: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func TestOrderUsesImmutablePriceSnapshot(t *testing.T) {
	now := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	s := New("merchant-1", func() time.Time { return now })
	price := testPrice()
	order, err := s.CreateOrder("workspace-1", "account-1", "order-1", price)
	if err != nil {
		t.Fatal(err)
	}
	price.AmountMinor = 1
	price.Version = 4
	if order.Price.AmountMinor != 9900 || order.Price.Version != 3 {
		t.Fatalf("order price changed after source mutation: %+v", order.Price)
	}
	if _, err := s.CreateOrder("workspace-1", "account-1", "order-1", testPrice()); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate order error = %v", err)
	}
}

func TestOrdersListsOnlyTheRequestedWorkspaceInStableOrder(t *testing.T) {
	now := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	s := New("merchant-1", func() time.Time { return now })
	if _, err := s.CreateOrder("workspace-1", "account-1", "order-b", testPrice()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateOrder("workspace-2", "account-2", "order-x", testPrice()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateOrder("workspace-1", "account-1", "order-a", testPrice()); err != nil {
		t.Fatal(err)
	}
	orders := s.Orders("workspace-1")
	if len(orders) != 2 || orders[0].ID != "order-a" || orders[1].ID != "order-b" {
		t.Fatalf("workspace order list = %+v", orders)
	}
}

func TestNotificationValidatesMerchantAmountCurrencyAndIsIdempotent(t *testing.T) {
	now := time.Date(2026, 11, 22, 1, 2, 3, 0, time.UTC)
	s := New("merchant-1", func() time.Time { return now })
	if _, err := s.CreateOrder("workspace-1", "account-1", "order-1", testPrice()); err != nil {
		t.Fatal(err)
	}
	bad := Notification{OrderID: "order-1", Provider: "selected", ProviderTrade: "trade-1", Merchant: "wrong", Currency: CNY, AmountMinor: 9900, Success: true}
	if _, err := s.ApplyNotification(bad); !errors.Is(err, ErrAmountMismatch) {
		t.Fatalf("merchant mismatch error = %v", err)
	}
	good := bad
	good.Merchant = "merchant-1"
	receipt, err := s.ApplyNotification(good)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.ApplyNotification(good)
	if err != nil || again != receipt {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	wrongAmount := good
	wrongAmount.ProviderTrade = "trade-2"
	wrongAmount.AmountMinor = 9800
	if _, err := s.ApplyNotification(wrongAmount); !errors.Is(err, ErrAmountMismatch) {
		t.Fatalf("amount mismatch error = %v", err)
	}
	order, ok := s.Order("order-1")
	if !ok || order.Status != OrderPaid || order.PaidAt == nil {
		t.Fatalf("order status = %+v, found=%v", order, ok)
	}
}

func TestLateSuccessAfterCloseIsRetainedAsClosedFact(t *testing.T) {
	s := New("merchant-1", time.Now)
	if _, err := s.CreateOrder("workspace-1", "account-1", "order-1", testPrice()); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseOrder("order-1"); err != nil {
		t.Fatal(err)
	}
	_, err := s.ApplyNotification(Notification{OrderID: "order-1", Provider: "selected", ProviderTrade: "trade-1", Merchant: "merchant-1", Currency: CNY, AmountMinor: 9900, Success: true})
	if !errors.Is(err, ErrOrderClosed) {
		t.Fatalf("late success error = %v", err)
	}
	order, _ := s.Order("order-1")
	if order.Status != OrderClosed {
		t.Fatalf("closed order changed to %+v", order)
	}
	if len(s.LatePayments()) != 1 {
		t.Fatalf("late payment facts = %d", len(s.LatePayments()))
	}
}

func TestRefundApprovalAndPartialResultAreIndependentFromPaymentStatus(t *testing.T) {
	s := New("merchant-1", time.Now)
	if _, err := s.CreateOrder("workspace-1", "account-1", "order-1", testPrice()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyNotification(Notification{OrderID: "order-1", Provider: "selected", ProviderTrade: "trade-1", Merchant: "merchant-1", Currency: CNY, AmountMinor: 9900, Success: true}); err != nil {
		t.Fatal(err)
	}
	refund, err := s.RequestRefund("refund-1", "order-1", 4900)
	if err != nil || refund.Status != RefundPending {
		t.Fatalf("request = %+v, %v", refund, err)
	}
	refund, err = s.ApproveRefund("refund-1", true)
	if err != nil || refund.Status != RefundApproved || refund.ApprovedAt == nil {
		t.Fatalf("approval = %+v, %v", refund, err)
	}
	refund, err = s.RecordRefundResult("refund-1", "provider-refund-1", 2400, true)
	if err != nil || refund.Status != RefundPartial {
		t.Fatalf("partial result = %+v, %v", refund, err)
	}
	order, _ := s.Order("order-1")
	if order.Status != OrderPaid {
		t.Fatalf("refund changed payment status = %s", order.Status)
	}
	refund, err = s.RecordRefundResult("refund-1", "provider-refund-1", 2400, true)
	if err != nil || refund.Status != RefundPartial {
		t.Fatalf("replayed result = %+v, %v", refund, err)
	}
}

func TestReconcileUsesProviderFactAndRejectsCrossOrderResult(t *testing.T) {
	s := New("merchant-1", time.Now)
	if _, err := s.CreateOrder("workspace-1", "account-1", "order-1", testPrice()); err != nil {
		t.Fatal(err)
	}
	n := Notification{OrderID: "order-1", Provider: "selected", ProviderTrade: "trade-1", Merchant: "merchant-1", Currency: CNY, AmountMinor: 9900, Success: true}
	receipt, err := s.Reconcile(context.Background(), "order-1", fakeProvider{n: n})
	if err != nil || receipt.Credits != 1000 {
		t.Fatalf("reconcile = %+v, %v", receipt, err)
	}
	wrong := n
	wrong.OrderID = "other-order"
	if _, err := s.Reconcile(context.Background(), "order-1", fakeProvider{n: wrong}); !errors.Is(err, ErrConflict) {
		t.Fatalf("cross-order result = %v", err)
	}
}
