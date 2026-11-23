package platformconfig

import (
	"context"
	"encoding/json"

	"dianying.local/backend/internal/identity"
)

// Operations exposes the version lifecycle independently of the catalog.
// Every write rechecks the live admin identity within its transaction.
type Operations interface {
	ListOperationParameters(context.Context, identity.Session) ([]OperationParameter, error)
	ListOperationParameterVersions(context.Context, identity.Session, string) ([]OperationParameter, error)
	SaveOperationParameterDraft(context.Context, identity.Session, string, string, json.RawMessage, string) (OperationParameter, error)
	RollbackOperationParameter(context.Context, identity.Session, string, string, string, string) (OperationParameter, error)
	PublishOperationParameter(context.Context, identity.Session, string, string) (OperationParameter, error)
}

// Reader joins the caller's transaction. Publication and price changes acquire
// the same lock before reading so margin checks use a serialized policy version.
type Reader interface {
	Snapshot(context.Context, ReadStore) (OperationParameterSnapshot, error)
	Lock(context.Context, ReadStore) error
}

func (s *Service) Snapshot(ctx context.Context, store ReadStore) (OperationParameterSnapshot, error) {
	return ReadSnapshot(ctx, store)
}

func (s *Service) Lock(ctx context.Context, store ReadStore) error {
	return LockParameters(ctx, store)
}

var _ Operations = (*Service)(nil)
var _ Reader = (*Service)(nil)
