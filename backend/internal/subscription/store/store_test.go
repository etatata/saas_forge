package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	usecase "saasforge.local/backend/internal/subscription/usecase"
)

func TestStoreCreatesAndReadsCanonicalSubscription(t *testing.T) {
	q := &fakeQueryer{rows: []fakeRow{{values: []any{"sub-1", "workspace-1", "pro", "stripe", "remote-1", "active", time.Time{}}}, {values: []any{"sub-1", "workspace-1", "pro", "stripe", "remote-1", "active", time.Time{}}}}}
	s := New(q)
	subscription, err := s.Create(context.Background(), usecase.StartInput{WorkspaceID: "workspace-1", PlanKey: "pro", Provider: "stripe", ProviderSubscriptionID: "remote-1", Status: "active"})
	if err != nil || subscription.ID != "sub-1" {
		t.Fatalf("unexpected subscription: %#v err=%v", subscription, err)
	}
	loaded, err := s.Get(context.Background(), "sub-1")
	if err != nil || loaded.PlanKey != "pro" {
		t.Fatalf("unexpected loaded subscription: %#v err=%v", loaded, err)
	}
	if !strings.Contains(q.queries[0], "INSERT INTO subscriptions") || !strings.Contains(q.queries[1], "FROM subscriptions") {
		t.Fatalf("subscription queries used the wrong table: %#v", q.queries)
	}
}

func TestStoreUpdatesSubscriptionStatus(t *testing.T) {
	q := &fakeQueryer{}
	if err := New(q).UpdateStatus(context.Background(), "sub-1", "past_due", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(q.queries[0], "UPDATE subscriptions") || !strings.Contains(q.queries[0], "current_period_end") {
		t.Fatalf("unexpected subscription update query: %s", q.queries[0])
	}
}

func TestStoreReadsLatestSubscriptionForWorkspace(t *testing.T) {
	q := &fakeQueryer{rows: []fakeRow{{values: []any{"sub-2", "workspace-1", "pro", "stripe", "remote-2", "active", time.Time{}}}}}
	loaded, err := New(q).GetForWorkspace(context.Background(), "workspace-1")
	if err != nil || loaded.ID != "sub-2" || loaded.WorkspaceID != "workspace-1" {
		t.Fatalf("unexpected workspace subscription: %#v err=%v", loaded, err)
	}
	if !strings.Contains(q.queries[0], "WHERE s.workspace_id = $1::uuid") || !strings.Contains(q.queries[0], "ORDER BY s.updated_at DESC") {
		t.Fatalf("workspace subscription query did not scope and order by workspace: %s", q.queries[0])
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

type fakeRow struct{ values []any }

func (r fakeRow) Scan(dest ...any) error {
	if len(r.values) != len(dest) {
		return errors.New("scan value count mismatch")
	}
	for i, value := range r.values {
		switch target := dest[i].(type) {
		case *string:
			*target = value.(string)
		case *time.Time:
			*target = value.(time.Time)
		default:
			return errors.New("unsupported scan destination")
		}
	}
	return nil
}

var _ pgx.Row = fakeRow{}
