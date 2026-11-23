package application

import (
	"context"
	"database/sql"
	"time"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
)

func recordTaskWaitTx(ctx context.Context, tx *sql.Tx, store creation.TaskWaitStore, wid, task string, kind creation.TaskWaitKind) error {
	snapshot, err := platformconfig.ReadSnapshot(ctx, platformconfigstore.New(tx))
	if err != nil {
		return err
	}
	policy, err := snapshot.InactivityTiming()
	if err != nil {
		return err
	}
	return creation.RecordTaskWaitTx(ctx, store, wid, task, kind, creation.TaskWaitPolicy(policy))
}

func requireTaskWaitUnexpired(ctx context.Context, store *creationstore.Store, deadline time.Time) error {
	if deadline.IsZero() {
		return nil
	}
	now, err := store.DBNow(ctx)
	if err == nil && !now.Before(deadline) {
		return kernel.ErrConflict
	}
	return err
}
