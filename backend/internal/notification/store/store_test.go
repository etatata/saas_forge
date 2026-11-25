package store

import (
	"context"
	"errors"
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
