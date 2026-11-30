package infra

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/kernel"
)

// WorkspacePreferences keeps the user-owned preference in the same transaction
// as the workspace membership read or change.
type WorkspacePreferences struct{}

func (WorkspacePreferences) LockPreference(ctx context.Context, tx pgx.Tx, userID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT COALESCE(default_workspace_id::text,'') FROM users WHERE id=$1 FOR NO KEY UPDATE`, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", kernel.ErrNotFound
	}
	return id, err
}
func (WorkspacePreferences) SavePreference(ctx context.Context, tx pgx.Tx, userID, workspaceID string) error {
	_, err := tx.Exec(ctx, `UPDATE users SET default_workspace_id=NULLIF($2,'')::uuid,updated_at=now() WHERE id=$1`, userID, workspaceID)
	return err
}
