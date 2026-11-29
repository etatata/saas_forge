package identity

import (
	"context"

	"saasforge.local/backend/internal/identity/facts"
)

// ExecutionActorStore is bound to the caller's transaction. A trusted worker
// supplies the actor from the accepted request, never from a fabricated session.
type ExecutionActorStore interface {
	LockUserAccounts(context.Context, []string) ([]string, error)
	ReadUser(context.Context, string) (facts.UserRecord, error)
}

// LockUserExecutionActor keeps the account lock before reading its current
// status. A disabled actor is distinct from missing identity or storage failure;
// the use case decides whether to suspend execution or reject an admin action.
func LockUserExecutionActor(ctx context.Context, store ExecutionActorStore, actorID string) (bool, error) {
	locked, err := store.LockUserAccounts(ctx, []string{actorID})
	if err != nil {
		return false, err
	}
	if len(locked) != 1 {
		return false, ErrForbidden
	}
	actor, err := store.ReadUser(ctx, actorID)
	if err != nil {
		return false, err
	}
	return actor.User.Status == "active", nil
}
