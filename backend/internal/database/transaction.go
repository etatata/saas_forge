package database

import (
	"context"
	"database/sql"
)

// TxPort is a narrow transaction capability for adapters that must not receive
// the shared database pool. It intentionally exposes only one transaction
// boundary and never the underlying *sql.DB.
type TxPort struct{ db *sql.DB }

func NewTxPort(db *sql.DB) TxPort { return TxPort{db: db} }

func (p TxPort) WithinTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return WithinTx(ctx, p.db, fn)
}

// WithinTx commits a successful local operation and rolls back errors or panics.
// Callers must not perform network side effects in this callback or retry it blindly.
func WithinTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	return WithinTxOptions(ctx, db, nil, fn)
}

func WithinTxOptions(ctx context.Context, db *sql.DB, options *sql.TxOptions, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, options)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// WithSavepoint rolls back a failed item without discarding other items in the
// transaction. A transaction error means the caller must abort the outer unit.
func WithSavepoint(ctx context.Context, tx *sql.Tx, fn func() error) (itemErr, transactionErr error) {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT atomic_item"); err != nil {
		return nil, err
	}
	itemErr = fn()
	if itemErr != nil {
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT atomic_item"); err != nil {
			return itemErr, err
		}
	}
	_, transactionErr = tx.ExecContext(ctx, "RELEASE SAVEPOINT atomic_item")
	return itemErr, transactionErr
}
