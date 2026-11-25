package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestStoreAppendUsesCanonicalLedgerAndRejectsMissingRepository(t *testing.T) {
	if _, err := New(nil).Append(context.Background(), "workspace", 10, "grant", "key", nil); err == nil {
		t.Fatal("expected missing repository error")
	}

	queryer := &fakeQueryer{row: fakeRow{values: []any{
		"00000000-0000-0000-0000-000000000001", "workspace", int64(10), "grant", "key", []byte(`{}`), true,
	}}}
	entry, err := New(queryer).Append(context.Background(), "workspace", 10, "grant", "key", nil)
	if err != nil {
		t.Fatal(err)
	}
	if entry.WorkspaceID != "workspace" || entry.Amount != 10 || queryer.query == "" {
		t.Fatalf("unexpected entry: %#v", entry)
	}
	if !contains(queryer.query, "credit_ledger") || !contains(queryer.query, "credit_accounts") {
		t.Fatalf("query is not canonical credit SQL: %s", queryer.query)
	}
}

func contains(value, fragment string) bool {
	for i := 0; i+len(fragment) <= len(value); i++ {
		if value[i:i+len(fragment)] == fragment {
			return true
		}
	}
	return false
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
	if len(r.values) != len(dest) {
		return errors.New("scan value count mismatch")
	}
	for i, value := range r.values {
		switch target := dest[i].(type) {
		case *string:
			*target = value.(string)
		case *int64:
			*target = value.(int64)
		case *[]byte:
			*target = value.([]byte)
		case *bool:
			*target = value.(bool)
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
