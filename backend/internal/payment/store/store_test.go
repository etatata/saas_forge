package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestStoreCreatesIdempotentOrderAndRecordsWebhook(t *testing.T) {
	q := &fakeQueryer{rows: []fakeRow{
		{values: []any{"order-1", "workspace-1", "plan-1", "stripe", "pending", int64(1200), "USD"}},
		{values: []any{true}},
	}}
	s := New(q)
	order, err := s.CreateOrder(context.Background(), OrderInput{WorkspaceID: "workspace-1", PlanID: "plan-1", Provider: "stripe", IdempotencyKey: "checkout-1", AmountMinor: 1200, Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if order.ID != "order-1" || !strings.Contains(q.queries[0], "payment_orders") || !strings.Contains(q.queries[0], "idempotency_key") {
		t.Fatalf("unexpected order %#v or query %q", order, q.queries[0])
	}
	created, err := s.RecordWebhook(context.Background(), WebhookInput{Provider: "stripe", EventID: "event-1", Payload: []byte(`{"type":"checkout"}`)})
	if err != nil || !created {
		t.Fatalf("expected webhook insertion, created=%v err=%v", created, err)
	}
	if !strings.Contains(q.queries[1], "payment_webhook_events") {
		t.Fatalf("unexpected webhook query %q", q.queries[1])
	}
}

func TestStoreUpdatesOrderStatusThroughCanonicalPaymentTable(t *testing.T) {
	q := &fakeQueryer{}
	if err := New(q).UpdateOrderStatus(context.Background(), "order-1", "completed", "provider-1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(q.queries[0], "payment_orders") || !strings.Contains(q.queries[0], "provider_order_id") {
		t.Fatalf("unexpected payment status query %q", q.queries[0])
	}
}

type fakeQueryer struct {
	queries []string
	rows    []fakeRow
}

func (f *fakeQueryer) Exec(_ context.Context, query string, _ ...any) (pgconn.CommandTag, error) {
	f.queries = append(f.queries, query)
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (f *fakeQueryer) QueryRow(_ context.Context, query string, _ ...any) pgx.Row {
	f.queries = append(f.queries, query)
	row := f.rows[0]
	f.rows = f.rows[1:]
	return row
}

func (f *fakeQueryer) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("query rows not implemented in fake")
}

type fakeRow struct{ values []any }

func (r fakeRow) Scan(dest ...any) error {
	if len(r.values) != len(dest) {
		return errors.New("scan value count mismatch")
	}
	for i, value := range r.values {
		switch target := dest[i].(type) {
		case *string:
			*target = value.(string)
		case *int64:
			*target = value.(int64)
		case *bool:
			*target = value.(bool)
		default:
			return errors.New("unsupported scan destination")
		}
	}
	return nil
}

var _ pgx.Row = fakeRow{}
