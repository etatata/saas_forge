package filevaultstore

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/filevault/port"
	files "saasforge.local/backend/internal/filevault/usecase"
)

// ClaimDelete runs inside the same transaction as the control-plane admission.
func ClaimDelete(ctx context.Context, tx pgx.Tx, wid, id string, op port.ProjectOperation) error {
	tag, err := tx.Exec(ctx, `UPDATE storage_objects SET deleted_at=clock_timestamp(),delete_operation_id=$3,delete_revision=$4
 WHERE workspace_id=$1 AND id::text=$2 AND logical_key IS NOT NULL AND content_sha256 IS NOT NULL AND private AND deleted_at IS NULL`, wid, id, op.ID, op.Revision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	var deleted bool
	err = tx.QueryRow(ctx, "SELECT deleted_at IS NOT NULL FROM storage_objects WHERE workspace_id=$1 AND id::text=$2 AND private", wid, id).Scan(&deleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return files.ErrNotFound
	}
	if err != nil {
		return err
	}
	if deleted {
		return files.ErrAlreadyDeleted
	}
	return files.ErrIntegrity
}
func (p *ProjectFiles) DeleteReceipt(ctx context.Context, wid, id string) (files.DeleteReceipt, error) {
	var d files.DeleteReceipt
	err := p.DB.QueryRow(ctx, `SELECT id::text,workspace_id::text,logical_key,delete_operation_id::text,delete_revision,source_delete_confirmed
 FROM storage_objects WHERE workspace_id=$1 AND id::text=$2 AND delete_operation_id IS NOT NULL`, wid, id).Scan(&d.ID, &d.Workspace, &d.Key, &d.Operation, &d.Revision, &d.Confirmed)
	if errors.Is(err, pgx.ErrNoRows) {
		err = files.ErrNotFound
	}
	return d, err
}
func (p *ProjectFiles) PendingDeletes(ctx context.Context) ([]files.DeleteReceipt, error) {
	rows, err := p.DB.Query(ctx, "SELECT id::text,workspace_id::text FROM storage_objects WHERE delete_operation_id IS NOT NULL ORDER BY deleted_at LIMIT 64")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (files.DeleteReceipt, error) {
		var d files.DeleteReceipt
		err := r.Scan(&d.ID, &d.Workspace)
		return d, err
	})
}
func (p *ProjectFiles) ConfirmSourceDelete(ctx context.Context, id string) error {
	_, err := p.DB.Exec(ctx, "UPDATE storage_objects SET source_delete_confirmed=true WHERE delete_operation_id=$1", id)
	return err
}
func (p *ProjectFiles) ClearDelete(ctx context.Context, id string) error {
	_, err := p.DB.Exec(ctx, "UPDATE storage_objects SET delete_operation_id=NULL WHERE delete_operation_id=$1 AND source_delete_confirmed", id)
	return err
}
