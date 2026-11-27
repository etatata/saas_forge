package filevaultstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"saasforge.local/backend/internal/filevault"
	"saasforge.local/backend/internal/kernel"
)

type GeneratedStore struct{ tx *sql.Tx }

func NewGeneratedStore(tx *sql.Tx) *GeneratedStore { return &GeneratedStore{tx: tx} }
func (s *GeneratedStore) DBNow(ctx context.Context) (time.Time, error) {
	var at time.Time
	err := s.tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&at)
	return at.UTC(), err
}
func (s *GeneratedStore) FindGenerated(ctx context.Context, wid, version string) (filevault.GeneratedRecord, bool, error) {
	var r filevault.GeneratedRecord
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT f.workspace_id::text,f.created_by::text,f.id::text,v.id::text,p.storage_key,v.sha256,v.byte_size,v.media,v.created_at FROM files f JOIN file_versions v ON v.workspace_id=f.workspace_id AND v.file_id=f.id JOIN file_replicas p ON p.workspace_id=v.workspace_id AND p.version_id=v.id AND p.provider='local-development' WHERE v.workspace_id=$1 AND v.id=$2 AND v.state='ready'`, wid, version).Scan(&r.WorkspaceID, &r.CreatorID, &r.FileID, &r.VersionID, &r.StorageKey, &r.SHA256, &r.ByteSize, &raw, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	if json.Unmarshal(raw, &r.Media) != nil {
		return r, false, kernel.ErrConflict
	}
	return r, true, nil
}
func (s *GeneratedStore) InsertGenerated(ctx context.Context, r filevault.GeneratedRecord) error {
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'合成成片',$4)`, r.FileID, r.WorkspaceID, r.CreatorID, r.CreatedAt); err != nil {
		return err
	}
	raw, err := json.Marshal(r.Media)
	if err != nil {
		return err
	}
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,'ready',$4,$5,$6,'dev-media-v1',$7)`, r.VersionID, r.WorkspaceID, r.FileID, r.SHA256, r.ByteSize, raw, r.CreatedAt); err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO file_replicas(id,workspace_id,version_id,provider,storage_key,sha256,byte_size,state,created_at) VALUES($1,$2,$3,'local-development',$4,$5,$6,'ready',$7)`, kernel.NewID(), r.WorkspaceID, r.VersionID, r.StorageKey, r.SHA256, r.ByteSize, r.CreatedAt)
	return err
}

var _ filevault.GeneratedStore = (*GeneratedStore)(nil)
