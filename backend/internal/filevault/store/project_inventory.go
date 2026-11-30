package filevaultstore

import (
	"context"
	"github.com/jackc/pgx/v5"
)

// ProjectFilesExist protects the initial publication of a deployment with
// pre-existing private objects. It participates in the storage cutover transaction.
func ProjectFilesExist(ctx context.Context, tx pgx.Tx) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM storage_objects WHERE private AND deleted_at IS NULL)`).Scan(&exists)
	return exists, err
}
