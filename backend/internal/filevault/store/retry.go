package filevaultstore

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/filevault"
	"saasforge.local/backend/internal/kernel"
)

type RetryStore struct {
	tx       *sql.Tx
	audit    func(context.Context, kernel.Actor, string, string) error
	metadata func(context.Context, string, string, *filevault.Upload) error
}

func NewRetryStore(tx *sql.Tx, audit func(context.Context, kernel.Actor, string, string) error, metadata func(context.Context, string, string, *filevault.Upload) error) *RetryStore {
	return &RetryStore{tx: tx, audit: audit, metadata: metadata}
}

func (s *RetryStore) LockRetryUpload(ctx context.Context, wid, id string) (filevault.Upload, error) {
	return s.readUpload(ctx, "", wid, id)
}

func (s *RetryStore) ResetRejectedUpload(ctx context.Context, wid, id, versionID string) error {
	if _, err := s.tx.ExecContext(ctx, "UPDATE file_versions SET state='pending',sha256=NULL,byte_size=NULL,media=NULL WHERE id=$1", versionID); err != nil {
		return err
	}
	_, err := s.tx.ExecContext(ctx, "UPDATE upload_sessions SET state='uploaded',failure_code=NULL WHERE workspace_id=$1 AND id=$2", wid, id)
	return err
}

func (s *RetryStore) AuditRetry(ctx context.Context, actor kernel.Actor, wid, id string) error {
	if s.audit == nil {
		return kernel.ErrInvalid
	}
	return s.audit(ctx, actor, wid, id)
}

func (s *RetryStore) ReadOwnedRetryUpload(ctx context.Context, userID, wid, id string) (filevault.Upload, error) {
	return s.readUpload(ctx, userID, wid, id)
}

func (s *RetryStore) readUpload(ctx context.Context, userID, wid, id string) (filevault.Upload, error) {
	var lockedID string
	err := s.tx.QueryRowContext(ctx, `SELECT id::text FROM upload_sessions WHERE id::text=$1 AND workspace_id::text=$2 AND ($3='' OR user_id::text=$3) FOR UPDATE`, id, wid, userID).Scan(&lockedID)
	if err == sql.ErrNoRows {
		return filevault.Upload{}, kernel.ErrNotFound
	}
	if err != nil {
		return filevault.Upload{}, err
	}
	out, err := New(s.tx).InputMetadata(ctx, wid, lockedID)
	if err != nil {
		return out, err
	}
	out.ExpiresAt = out.ExpiresAt.UTC()
	if s.metadata != nil {
		err = s.metadata(ctx, wid, out.VersionID, &out)
	}
	return out, err
}

var _ filevault.RetryStore = (*RetryStore)(nil)
