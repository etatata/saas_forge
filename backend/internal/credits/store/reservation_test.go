package store

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestReserveWritesLedgerInsideLockedTransaction(t *testing.T) {
	tx := &fakeTx{rows: []pgx.Row{fakeRow{values: []any{"reservation-1", "workspace-1", int64(5), "reserved", []byte(`{"run":"1"}`), true}}}}
	reservation, err := New(nil).Reserve(context.Background(), tx, "workspace-1", 5, "run-1", []byte(`{"run":"1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if reservation.ID != "reservation-1" || !strings.Contains(tx.queries[0], "FOR UPDATE") || !strings.Contains(tx.queries[0], "credit_ledger") {
		t.Fatalf("reservation SQL must lock balance and append ledger: %#v", tx.queries)
	}
}

func TestSettleReturnsUnusedCreditsAndAppendsRefundLedger(t *testing.T) {
	tx := &fakeTx{rows: []pgx.Row{fakeRow{values: []any{int64(1)}}}}
	if err := New(nil).Settle(context.Background(), tx, "reservation-1", 3); err != nil {
		t.Fatal(err)
	}
	if len(tx.queries) != 1 || !strings.Contains(tx.queries[0], "credit_ledger") || !strings.Contains(tx.queries[0], "balance") {
		t.Fatalf("settlement SQL must refund unused credits atomically: %#v", tx.queries)
	}
}

func TestReserveRechecksConcurrentIdempotencyInsert(t *testing.T) {
	tx := &fakeTx{rows: []pgx.Row{errorRow{err: pgx.ErrNoRows}, fakeRow{values: []any{"reservation-1", "workspace-1", int64(5), "reserved", []byte(`{"run":"1"}`)}}}}
	reservation, err := New(nil).Reserve(context.Background(), tx, "workspace-1", 5, "run-1", []byte(`{"run":"1"}`))
	if err != nil || reservation.ID != "reservation-1" {
		t.Fatalf("expected concurrent idempotent reservation, got %#v err=%v", reservation, err)
	}
	if len(tx.queries) != 2 || !strings.Contains(tx.queries[1], "FOR UPDATE") {
		t.Fatalf("expected idempotency recheck query, got %#v", tx.queries)
	}
}

type fakeTx struct {
	queries []string
	rows    []pgx.Row
}

type errorRow struct{ err error }

func (r errorRow) Scan(...any) error { return r.err }

func (f *fakeTx) Begin(context.Context) (pgx.Tx, error) { return f, nil }
func (f *fakeTx) Commit(context.Context) error          { return nil }
func (f *fakeTx) Rollback(context.Context) error        { return nil }
func (f *fakeTx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
func (f *fakeTx) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }
func (f *fakeTx) LargeObjects() pgx.LargeObjects                         { return pgx.LargeObjects{} }
func (f *fakeTx) Prepare(context.Context, string, string) (*pgconn.StatementDescription, error) {
	return nil, nil
}
func (f *fakeTx) Exec(_ context.Context, query string, _ ...any) (pgconn.CommandTag, error) {
	f.queries = append(f.queries, query)
	return pgconn.NewCommandTag("UPDATE 1"), nil
}
func (f *fakeTx) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, nil }
func (f *fakeTx) QueryRow(_ context.Context, query string, _ ...any) pgx.Row {
	f.queries = append(f.queries, query)
	if len(f.rows) == 0 {
		return fakeRow{values: []any{int64(0)}}
	}
	row := f.rows[0]
	f.rows = f.rows[1:]
	return row
}
func (f *fakeTx) Conn() *pgx.Conn { return nil }

var _ pgx.Tx = (*fakeTx)(nil)
