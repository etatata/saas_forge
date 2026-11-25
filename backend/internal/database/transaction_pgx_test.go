package database

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestWithinPgxTxCommitsSuccessfulOperation(t *testing.T) {
	pool := &fakePgxBeginner{tx: newFakePgxTx()}
	called := false

	if err := WithinPgxTx(context.Background(), pool, func(tx pgx.Tx) error {
		called = tx != nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("transaction callback was not called")
	}
	if got := pool.tx.commits; got != 1 {
		t.Fatalf("commits = %d, want 1", got)
	}
	if got := pool.tx.rollbacks; got != 0 {
		t.Fatalf("rollbacks = %d, want 0", got)
	}
}

func TestWithinPgxTxRollsBackRejectedOperation(t *testing.T) {
	pool := &fakePgxBeginner{tx: newFakePgxTx()}
	want := errors.New("rejected")

	if err := WithinPgxTx(context.Background(), pool, func(pgx.Tx) error { return want }); !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
	if got := pool.tx.commits; got != 0 {
		t.Fatalf("commits = %d, want 0", got)
	}
	if got := pool.tx.rollbacks; got != 1 {
		t.Fatalf("rollbacks = %d, want 1", got)
	}
}

func TestWithinPgxTxOptionsUsesRequestedOptions(t *testing.T) {
	pool := &fakePgxBeginner{tx: newFakePgxTx()}
	want := pgx.TxOptions{IsoLevel: pgx.Serializable, AccessMode: pgx.ReadOnly}

	if err := WithinPgxTxOptions(context.Background(), pool, want, func(pgx.Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !pool.usedOptions || pool.options != want {
		t.Fatalf("begin options = %#v, want %#v", pool.options, want)
	}
}

func TestWithinPgxTxPanicsAfterRollingBack(t *testing.T) {
	pool := &fakePgxBeginner{tx: newFakePgxTx()}

	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("transaction panic was swallowed")
			}
		}()
		_ = WithinPgxTx(context.Background(), pool, func(pgx.Tx) error { panic("boom") })
	}()
	if got := pool.tx.rollbacks; got != 1 {
		t.Fatalf("rollbacks = %d, want 1", got)
	}
}

func TestWithPgxSavepointRollsBackOnlyNestedOperation(t *testing.T) {
	outer := newFakePgxTx()
	want := errors.New("item rejected")

	itemErr, transactionErr := WithPgxSavepoint(context.Background(), outer, func() error { return want })
	if !errors.Is(itemErr, want) {
		t.Fatalf("item error = %v, want %v", itemErr, want)
	}
	if transactionErr != nil {
		t.Fatalf("transaction error = %v, want nil", transactionErr)
	}
	if len(outer.children) != 1 {
		t.Fatalf("nested transactions = %d, want 1", len(outer.children))
	}
	if got := outer.children[0].rollbacks; got != 1 {
		t.Fatalf("nested rollbacks = %d, want 1", got)
	}
}

func TestWithPgxSavepointCommitsNestedOperation(t *testing.T) {
	outer := newFakePgxTx()

	itemErr, transactionErr := WithPgxSavepoint(context.Background(), outer, func() error { return nil })
	if itemErr != nil || transactionErr != nil {
		t.Fatalf("item error = %v, transaction error = %v", itemErr, transactionErr)
	}
	if len(outer.children) != 1 {
		t.Fatalf("nested transactions = %d, want 1", len(outer.children))
	}
	if got := outer.children[0].commits; got != 1 {
		t.Fatalf("nested commits = %d, want 1", got)
	}
}

type fakePgxBeginner struct {
	tx          *fakePgxTx
	beginErr    error
	options     pgx.TxOptions
	usedOptions bool
}

func (p *fakePgxBeginner) Begin(context.Context) (pgx.Tx, error) {
	if p.beginErr != nil {
		return nil, p.beginErr
	}
	return p.tx, nil
}

func (p *fakePgxBeginner) BeginTx(_ context.Context, options pgx.TxOptions) (pgx.Tx, error) {
	p.options = options
	p.usedOptions = true
	return p.Begin(context.Background())
}

type fakePgxTx struct {
	commits   int
	rollbacks int
	children  []*fakePgxTx
	closed    bool
}

func newFakePgxTx() *fakePgxTx { return &fakePgxTx{} }

func (tx *fakePgxTx) Begin(context.Context) (pgx.Tx, error) {
	child := newFakePgxTx()
	tx.children = append(tx.children, child)
	return child, nil
}

func (tx *fakePgxTx) Commit(context.Context) error {
	if tx.closed {
		return pgx.ErrTxClosed
	}
	tx.closed = true
	tx.commits++
	return nil
}

func (tx *fakePgxTx) Rollback(context.Context) error {
	if tx.closed {
		return pgx.ErrTxClosed
	}
	tx.closed = true
	tx.rollbacks++
	return nil
}

func (tx *fakePgxTx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}

func (tx *fakePgxTx) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }

func (tx *fakePgxTx) LargeObjects() pgx.LargeObjects { return pgx.LargeObjects{} }

func (tx *fakePgxTx) Prepare(context.Context, string, string) (*pgconn.StatementDescription, error) {
	return nil, nil
}

func (tx *fakePgxTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (tx *fakePgxTx) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, nil }

func (tx *fakePgxTx) QueryRow(context.Context, string, ...any) pgx.Row { return nil }

func (tx *fakePgxTx) Conn() *pgx.Conn { return nil }
