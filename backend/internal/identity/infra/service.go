//go:build legacy

// Package infra owns the legacy identity transaction lifecycle and SQL adapters.
//
// The production composition root uses pgx_auth.go. This compatibility surface
// is available only to explicit legacy builds while its callers migrate.
package infra

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"saasforge.local/backend/internal/database"
	"saasforge.local/backend/internal/identity"
	"saasforge.local/backend/internal/identity/store"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/workspace"
)

// Configure binds pool reads and transaction callbacks. Every capability in a
// transaction callback shares this exact tx.
func Configure(db *sql.DB, cfg identity.Config) identity.Config {
	cfg.Store = store.New(db)
	cfg.Transact = func(ctx context.Context, fn func(identity.Store) error) error {
		return database.WithinTx(ctx, db, func(tx *sql.Tx) error { return fn(store.New(tx)) })
	}
	return cfg
}

// Transactions is supplied to application and adapter constructors that need
// SQL callbacks. Domain services receive semantic capabilities instead.
type Transactions struct {
	DB       *sql.DB
	Identity *identity.Service
}

func (t Transactions) WithinTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return database.WithinTx(ctx, t.DB, fn)
}
func (t Transactions) WithAdminTx(ctx context.Context, session identity.Session, permission string, fn func(*sql.Tx, string) error) error {
	return t.WithinTx(ctx, func(tx *sql.Tx) error {
		op, err := t.Identity.Bind(store.New(tx)).VerifyAdmin(ctx, session, permission)
		if err != nil {
			return err
		}
		return fn(tx, op.ID)
	})
}

// WithAdminSnapshotTx keeps the authorization and all report source reads in
// one repeatable-read transaction, with the same shared operator lock.
func (t Transactions) WithAdminSnapshotTx(ctx context.Context, session identity.Session, permission string, fn func(*sql.Tx, string) error) error {
	for range 2 {
		authorizationRace := false
		err := database.WithinTxOptions(ctx, t.DB, &sql.TxOptions{Isolation: sql.LevelRepeatableRead}, func(tx *sql.Tx) error {
			op, err := t.Identity.Bind(snapshotIdentityStore{store.New(tx)}).VerifyAdmin(ctx, session, permission)
			if err != nil {
				var state interface{ SQLState() string }
				authorizationRace = errors.As(err, &state) && state.SQLState() == "40001"
				return err
			}
			return fn(tx, op.ID)
		})
		if !authorizationRace {
			return err
		}
		// Retry from a fresh snapshot when a row changed while acquiring
		// authorization locks, before any report work ran.
	}
	return kernel.ErrConflict
}

type snapshotIdentityStore struct{ *store.Store }

func (s snapshotIdentityStore) SessionValid(ctx context.Context, domain identity.Domain, digest, actor string, version int64, at time.Time) (bool, error) {
	// Detect a session changed after snapshot acquisition and serialize logout
	// with a completed check for the remainder of the report transaction.
	return s.SessionValidForShare(ctx, domain, digest, actor, version, at)
}

// RevalidateAdminTx checks the live session after business locks within an
// authorized transaction. The original permission lock stays held.
func (t Transactions) RevalidateAdminTx(ctx context.Context, tx *sql.Tx, session identity.Session, permission string) error {
	if tx == nil || t.Identity == nil {
		return kernel.ErrInvalid
	}
	_, err := t.Identity.Bind(store.New(tx)).VerifyAdmin(ctx, session, permission)
	return err
}

// WithFreshAdminTx keeps operational money requests and their domain postings
// inside one current, step-up-authorized transaction, including late waits.
func (t Transactions) WithFreshAdminTx(ctx context.Context, session identity.Session, permission string, fn func(*sql.Tx, string) error) error {
	if fn == nil || t.Identity == nil {
		return kernel.ErrInvalid
	}
	return t.WithAdminTx(ctx, session, permission, func(tx *sql.Tx, actor string) error {
		bound := t.Identity.Bind(store.New(tx))
		if err := bound.RequireFresh(ctx, session); err != nil {
			return err
		}
		if err := fn(tx, actor); err != nil {
			return err
		}
		if _, err := bound.VerifyAdmin(ctx, session, permission); err != nil {
			return err
		}
		return bound.RequireFresh(ctx, session)
	})
}

func (t Transactions) WithWorkspaceTx(ctx context.Context, session identity.Session, wid string, fn func(*sql.Tx) error) error {
	if session.IdentityDomain != kernel.Merchant {
		return kernel.ErrForbidden
	}
	if fn == nil || t.DB == nil {
		return kernel.ErrInvalid
	}
	return t.WithinTx(ctx, func(tx *sql.Tx) error {
		cap := store.New(tx)
		bound := t.Identity.Bind(cap)
		actor := kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID, WorkspaceID: wid}
		if err := workspace.Authorize(ctx, actor, cap.WorkspaceData(), func(ctx context.Context, lock bool) error {
			_, err := bound.VerifyMerchant(ctx, session, lock)
			return err
		}); err != nil {
			return err
		}
		return fn(tx)
	})
}

// WithWorkItemTx isolates a write for an item selected under WithWorkspaceTx.
func (t Transactions) WithWorkItemTx(ctx context.Context, tx *sql.Tx, fn func() error) (error, error) {
	return database.WithSavepoint(ctx, tx, fn)
}

// RevalidateWorkspaceTx is called only inside WithWorkspaceTx, after waiting on
// business locks. Existing authorization locks stay held; these are fresh reads,
// not a second transaction or a reverse acquisition of outer locks.
func (t Transactions) RevalidateWorkspaceTx(ctx context.Context, tx *sql.Tx, session identity.Session, wid string) error {
	if tx == nil || t.Identity == nil {
		return kernel.ErrInvalid
	}
	if session.IdentityDomain != kernel.Merchant {
		return kernel.ErrForbidden
	}
	cap := store.New(tx)
	if _, err := t.Identity.Bind(cap).VerifyMerchant(ctx, session, false); err != nil {
		return err
	}
	_, _, err := workspace.NameAndRole(ctx, cap.WorkspaceData(), session.UserID, wid, false)
	return err
}

// RevalidateWorkspaceFreshTx retains identity's private credential boundary for
// high-risk workspace writes already running in an authorized transaction.
func (t Transactions) RevalidateWorkspaceFreshTx(ctx context.Context, tx *sql.Tx, session identity.Session, wid string) error {
	if err := t.RevalidateWorkspaceTx(ctx, tx, session, wid); err != nil {
		return err
	}
	return t.Identity.Bind(store.New(tx)).VerifyMerchantFresh(ctx, session)
}

// AdminAudit appends the domain audit facts to the caller's authorized transaction.
func AdminAudit(ctx context.Context, tx *sql.Tx, actorID, targetID, action string, details map[string]any) error {
	return identity.AdminAudit(ctx, store.New(tx), actorID, targetID, action, details)
}
