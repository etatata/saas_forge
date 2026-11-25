package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PgxBeginner is the transaction capability required by the pgx helpers.
// *pgxpool.Pool implements it, while the interface also keeps transaction
// behavior directly testable without opening a network connection.
type PgxBeginner interface {
	Begin(context.Context) (pgx.Tx, error)
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

// PgxTxPort exposes a narrow semantic transaction boundary around a pool.
// Domain code should depend on a module-level transaction port instead of
// retaining this infrastructure value.
type PgxTxPort struct {
	pool *pgxpool.Pool
}

func NewPgxTxPort(pool *pgxpool.Pool) PgxTxPort { return PgxTxPort{pool: pool} }

func (p PgxTxPort) WithinTx(ctx context.Context, fn func(pgx.Tx) error) error {
	return WithinPgxTx(ctx, p.pool, fn)
}

func (p PgxTxPort) WithinTxOptions(ctx context.Context, options pgx.TxOptions, fn func(pgx.Tx) error) error {
	return WithinPgxTxOptions(ctx, p.pool, options, fn)
}

// WithinPgxTx commits a successful operation and rolls back rejected or
// panicking operations. Rollback after a successful commit is ignored because
// pgx reports pgx.ErrTxClosed in that case.
func WithinPgxTx(ctx context.Context, pool PgxBeginner, fn func(pgx.Tx) error) (err error) {
	if pool == nil {
		return errors.New("pgx transaction pool is required")
	}
	return withinPgxTx(ctx, func() (pgx.Tx, error) { return pool.Begin(ctx) }, fn)
}

func WithinPgxTxOptions(ctx context.Context, pool PgxBeginner, options pgx.TxOptions, fn func(pgx.Tx) error) (err error) {
	if pool == nil {
		return errors.New("pgx transaction pool is required")
	}
	return withinPgxTx(ctx, func() (pgx.Tx, error) { return pool.BeginTx(ctx, options) }, fn)
}

func withinPgxTx(ctx context.Context, begin func() (pgx.Tx, error), fn func(pgx.Tx) error) (err error) {
	if fn == nil {
		return errors.New("pgx transaction callback is required")
	}
	tx, err := begin()
	if err != nil {
		return err
	}
	if tx == nil {
		return errors.New("pgx transaction is nil")
	}
	defer func() {
		rollbackErr := tx.Rollback(ctx)
		if err == nil && rollbackErr != nil && !errors.Is(rollbackErr, pgx.ErrTxClosed) {
			err = rollbackErr
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// WithPgxSavepoint runs an item in a pgx pseudo-nested transaction. pgx
// implements Tx.Begin with a savepoint, so a rejected item rolls back only its
// work while leaving the outer transaction usable.
func WithPgxSavepoint(ctx context.Context, tx pgx.Tx, fn func() error) (itemErr, transactionErr error) {
	if tx == nil {
		return nil, errors.New("pgx transaction is required")
	}
	if fn == nil {
		return nil, errors.New("pgx savepoint callback is required")
	}
	nested, err := tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if nested == nil {
		return nil, fmt.Errorf("pgx savepoint transaction is nil")
	}
	closed := false
	defer func() {
		if !closed {
			_ = nested.Rollback(ctx)
		}
	}()

	itemErr = fn()
	if itemErr != nil {
		transactionErr = nested.Rollback(ctx)
		closed = true
		return itemErr, transactionErr
	}
	transactionErr = nested.Commit(ctx)
	closed = true
	return nil, transactionErr
}
