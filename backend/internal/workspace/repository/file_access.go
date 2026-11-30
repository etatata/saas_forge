package workspacestore

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

// LockFileWriter checks membership again in the transaction that publishes a verified upload.
func LockFileWriter(ctx context.Context, tx pgx.Tx, userID, workspaceID string) (bool, error) {
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT m.role IN ('owner','admin','member') AND w.restricted_at IS NULL
 FROM workspace_members m JOIN workspaces w ON w.id=m.workspace_id
 WHERE m.workspace_id=$1 AND m.user_id=$2 FOR SHARE OF m,w`, workspaceID, userID).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return allowed, err
}
