package merchant

import (
	"context"
	"database/sql"
	"time"

	"dianying.local/backend/internal/assets/facts"

	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type Store struct {
	tx       *sql.Tx
	projects facts.Projects
}

func New(tx *sql.Tx, projects facts.Projects) *Store { return &Store{tx: tx, projects: projects} }

// TxRunner supplies the caller's workspace-authorized transaction boundary.
type TxRunner interface {
	WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error
}

func Config(transactions TxRunner, merchantOrigin string, projects func(*sql.Tx) facts.Projects) facts.Config {
	if transactions == nil {
		return facts.Config{}
	}
	return facts.Config{MerchantOrigin: merchantOrigin, Transactions: func(ctx context.Context, session identity.Session, wid string, fn func(facts.Store) error) error {
		return transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error { return fn(New(tx, bindProjects(tx, projects))) })
	}, UploadHooks: func(session identity.Session) filevault.Hooks {
		check := func(actor kernel.Actor) error {
			if actor.UserID != session.UserID || actor.Domain != session.IdentityDomain {
				return identity.ErrForbidden
			}
			return nil
		}
		audit := func(tx *sql.Tx) func(context.Context, kernel.Actor, string, string, string) error {
			return func(ctx context.Context, _ kernel.Actor, wid, id, action string) error {
				_, err := New(tx, nil).AppendAudit(ctx, identity.NewID(), session.UserID, wid, id, action)
				return err
			}
		}
		return filevault.Hooks{Within: func(ctx context.Context, actor kernel.Actor, wid string, fn func(filevault.UploadStore) error) error {
			if err := check(actor); err != nil {
				return err
			}
			return transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
				return fn(filevaultstore.NewUploadStore(tx, audit(tx), New(tx, nil).AssetUploadMetadata, func(ctx context.Context, wid string) error {
					return workspace.RequireUnrestricted(ctx, workspacestore.New(tx), wid)
				}))
			})
		}, RetryWithin: func(ctx context.Context, actor kernel.Actor, wid string, fn func(filevault.RetryStore) error) error {
			if err := check(actor); err != nil {
				return err
			}
			return transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
				return fn(filevaultstore.NewRetryStore(tx, func(ctx context.Context, actor kernel.Actor, wid, id string) error {
					return audit(tx)(ctx, actor, wid, id, "asset_retry_requested")
				}, New(tx, nil).AssetUploadMetadata))
			})
		}}
	}}
}
func (s *Store) LockUpload(ctx context.Context, user, wid, id string) (filevault.Record, error) {
	return filevaultstore.NewUploadStore(s.tx, nil, s.AssetUploadMetadata, nil).LockUpload(ctx, user, wid, id)
}
func (s *Store) LocalReader(ctx context.Context, objects filevault.ObjectStore, wid, version string) (filevault.ReadHandle, error) {
	return filevaultstore.NewReaderStore(s.tx).LocalReader(ctx, objects, wid, version)
}
func (s *Store) PlatformReader(ctx context.Context, objects filevault.ObjectStore, file string) (filevault.ReadHandle, error) {
	return filevaultstore.NewReaderStore(s.tx).PlatformReader(ctx, objects, file)
}

var _ facts.Store = (*Store)(nil)

func bindProjects(tx *sql.Tx, bind func(*sql.Tx) facts.Projects) facts.Projects {
	if bind == nil {
		return nil
	}
	return bind(tx)
}
func (s *Store) LoadProject(ctx context.Context, wid, id string, lock bool) (string, int64, error) {
	if s.projects == nil {
		return "", 0, filevault.ErrUnavailable
	}
	return s.projects.LoadProject(ctx, wid, id, lock)
}
func (s *Store) CreateProject(ctx context.Context, wid, user, name, key string) (string, bool, error) {
	if s.projects == nil {
		return "", false, filevault.ErrUnavailable
	}
	return s.projects.CreateProject(ctx, wid, user, name, key)
}
func (s *Store) StaleStoryboard(ctx context.Context, wid, id string, revision int64) (bool, error) {
	if s.projects == nil {
		return false, filevault.ErrUnavailable
	}
	return s.projects.StaleStoryboard(ctx, wid, id, revision)
}
func (s *Store) ListProjectIDs(ctx context.Context, wid, query, cursor string, limit int) ([]string, *string, error) {
	if s.projects == nil {
		return nil, nil, filevault.ErrUnavailable
	}
	return s.projects.ListProjectIDs(ctx, wid, query, cursor, limit)
}
func (s *Store) AdoptProject(ctx context.Context, wid, id string, save func(int64) (bool, error)) error {
	if s.projects == nil {
		return filevault.ErrUnavailable
	}
	return s.projects.AdoptProject(ctx, wid, id, save)
}

// Project quote reads require application assembly with the owning domains.
func (s *Store) ReviewProjectQuotes(context.Context, string, string, int64, time.Time) (facts.QuoteReview, error) {
	return facts.QuoteReview{}, filevault.ErrUnavailable
}
