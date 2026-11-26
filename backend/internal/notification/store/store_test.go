package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"saasforge.local/backend/internal/notification"
)

func TestStoreEnqueueUsesCanonicalOutboxAndReturnsMessage(t *testing.T) {
	queryer := &fakeQueryer{row: fakeRow{values: []any{
		"00000000-0000-0000-0000-000000000001", "welcome", "zh-CN", "user@example.com", []byte(`{"name":"Ada"}`),
		"pending", 0, nil, nil,
	}}}
	store := New(queryer)
	message, err := store.Enqueue(context.Background(), notification.Message{Kind: "welcome", Locale: "zh-CN", Recipient: "user@example.com", Payload: map[string]string{"name": "Ada"}})
	if err != nil {
		t.Fatal(err)
	}
	if message.ID == "" || message.Kind != "welcome" || message.Recipient != "user@example.com" {
		t.Fatalf("unexpected message: %#v", message)
	}
	if queryer.query == "" || queryer.args == nil {
		t.Fatal("enqueue did not execute a query")
	}
}

func TestStoreClaimUsesSecondsForPostgresLeaseInterval(t *testing.T) {
	queryer := &fakeQueryer{row: fakeRow{values: []any{
		"00000000-0000-0000-0000-000000000001", "welcome", "zh-CN", "user@example.com", []byte(`{"name":"Ada"}`),
		"processing", 1, time.Time{},
	}}}
	_, claimed, err := New(queryer).Claim(context.Background(), "worker-1", 90*time.Second)
	if err != nil || !claimed {
		t.Fatalf("expected claimed message, claimed=%v err=%v", claimed, err)
	}
	if !strings.Contains(queryer.query, "interval '1 second'") {
		t.Fatalf("lease query must use a PostgreSQL-compatible seconds interval: %s", queryer.query)
	}
	if len(queryer.args) != 2 {
		t.Fatalf("unexpected claim args: %#v", queryer.args)
	}
	if seconds, ok := queryer.args[1].(float64); !ok || seconds != 90 {
		t.Fatalf("expected lease seconds, got %#v", queryer.args[1])
	}
}

func TestStoreGetReadsCanonicalOutboxMessage(t *testing.T) {
	queryer := &fakeQueryer{row: fakeRow{values: []any{
		"00000000-0000-0000-0000-000000000001", "welcome", "en-US", "user@example.com", []byte(`{"name":"Ada"}`), 2,
	}}}
	message, err := New(queryer).Get(context.Background(), "00000000-0000-0000-0000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if message.ID == "" || message.Kind != "welcome" || message.Locale != "en-US" || message.Recipient != "user@example.com" || message.Attempts != 2 || message.Payload["name"] != "Ada" {
		t.Fatalf("unexpected message: %#v", message)
	}
	if !strings.Contains(queryer.query, "FROM notification_outbox") {
		t.Fatalf("get query must use canonical notification outbox: %s", queryer.query)
	}
}

func TestStoreRejectsExplicitMessageIDPayloadConflict(t *testing.T) {
	queryer := &fakeQueryer{row: fakeRow{values: []any{
		"message-1", "welcome", "zh-CN", "user@example.com", []byte(`{"name":"Grace"}`),
		"pending", 1, nil, nil,
	}}}
	_, err := New(queryer).Enqueue(context.Background(), notification.Message{ID: "message-1", Kind: "welcome", Locale: "zh-CN", Recipient: "user@example.com", Payload: map[string]string{"name": "Ada"}})
	if !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("expected idempotency conflict, got %v", err)
	}
}

type fakeQueryer struct {
	query string
	args  []any
	row   fakeRow
}

func (f *fakeQueryer) Exec(_ context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	f.query, f.args = query, args
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (f *fakeQueryer) QueryRow(_ context.Context, query string, args ...any) pgx.Row {
	f.query, f.args = query, args
	return f.row
}

type fakeRow struct{ values []any }

func (r fakeRow) Scan(dest ...any) error {
	for i, value := range r.values {
		switch target := dest[i].(type) {
		case *string:
			*target = value.(string)
		case *[]byte:
			*target = value.([]byte)
		case *int:
			*target = value.(int)
		case **string:
			if value != nil {
				v := value.(string)
				*target = &v
			}
		case *time.Time:
			if value != nil {
				*target = value.(time.Time)
			}
		default:
			return errors.New("unsupported scan destination")
		}
	}
	return nil
}

var _ pgx.Row = fakeRow{}
