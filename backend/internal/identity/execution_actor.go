package identity

import (
	"context"

	"saasforge.local/backend/internal/identity/facts"
)

// ExecutionActorStore is bound to the caller's transaction. A trusted worker
// supplies the actor from the accepted request, never from a fabricated session.
type ExecutionActorStore interface {
	LockMerchantAccounts(context.Context, []string) ([]string, error)
	ReadMerchantUser(context.Context, string) (facts.MerchantUserRecord, error)
}

// LockMerchantExecutionActor keeps the account lock before reading its current
// status. A disabled actor is distinct from missing identity or storage failure;
// the use case decides whether to suspend execution or reject an admin action.
func LockMerchantExecutionActor(ctx context.Context, store ExecutionActorStore, actorID string) (bool, error) {
	locked, err := store.LockMerchantAccounts(ctx, []string{actorID})
	if err != nil {
		return false, err
	}
	if len(locked) != 1 {
		return false, ErrForbidden
	}
	actor, err := store.ReadMerchantUser(ctx, actorID)
	if err != nil {
		return false, err
	}
	return actor.User.Status == "active", nil
}
