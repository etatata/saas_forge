package filevaultstore

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/filevault"
	"saasforge.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"time"
)

type UploadStore struct {
	tx           *sql.Tx
	audit        func(context.Context, kernel.Actor, string, string, string) error
	metadata     func(context.Context, string, string, *filevault.Upload) error
	unrestricted func(context.Context, string) error
}

func NewUploadStore(tx *sql.Tx, audit func(context.Context, kernel.Actor, string, string, string) error, metadata func(context.Context, string, string, *filevault.Upload) error, unrestricted func(context.Context, string) error) *UploadStore {
	return &UploadStore{tx: tx, audit: audit, metadata: metadata, unrestricted: unrestricted}
}
func (s *UploadStore) LockUpload(ctx context.Context, user, wid, id string) (filevault.Record, error) {
	var r filevault.Record
	var hash, stage, token, failure sql.NullString
	var size sql.NullInt64
	var lease sql.NullTime
	var media []byte
	e := s.tx.QueryRowContext(ctx, `SELECT u.id::text,u.workspace_id::text,u.file_id::text,u.version_id::text,u.state,u.expires_at,u.expected_sha256,u.expected_bytes,u.content_type,u.staging_key,u.validation_token::text,u.lease_until,u.failure_code,v.sha256,v.byte_size,v.media,f.name FROM upload_sessions u JOIN file_versions v ON v.workspace_id=u.workspace_id AND v.id=u.version_id JOIN files f ON f.workspace_id=u.workspace_id AND f.id=u.file_id  WHERE u.id::text=$1 AND u.workspace_id::text=$2 AND ($3='' OR u.user_id::text=$3) FOR UPDATE OF u`, id, wid, user).Scan(&r.ID, &r.WorkspaceID, &r.FileID, &r.VersionID, &r.State, &r.ExpiresAt, &r.ExpectedSHA, &r.ExpectedSize, &r.ContentType, &stage, &token, &lease, &failure, &hash, &size, &media, &r.Name)
	if errors.Is(e, sql.ErrNoRows) {
		return r, kernel.ErrNotFound
	}
	if e != nil {
		return r, e
	}
	r.ExpiresAt = r.ExpiresAt.UTC()
	if lease.Valid {
		at := lease.Time
		r.LeaseUntil = &at
	}
	r.StagingKey = stage.String
	r.Token = token.String
	if failure.Valid {
		r.FailureCode = &failure.String
	}
	if hash.Valid {
		r.SHA256 = &hash.String
	}
	if size.Valid {
		r.ByteSize = &size.Int64
	}
	if len(media) > 0 {
		if e = json.Unmarshal(media, &r.Media); e != nil {
			return r, e
		}
	}
	if s.metadata != nil {
		if err := s.metadata(ctx, wid, r.VersionID, &r.Upload); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (s *UploadStore) FindUpload(ctx context.Context, wid, uid, key string) (string, string, bool, error) {
	var id, hash string
	err := s.tx.QueryRowContext(ctx, "SELECT id::text,payload_hash FROM upload_sessions WHERE workspace_id::text=$1 AND user_id=$2 AND idempotency_key=$3", wid, uid, key).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return id, hash, err == nil, err
}
func (s *UploadStore) RequireUnrestricted(ctx context.Context, wid string) error {
	if s.unrestricted == nil {
		return kernel.ErrForbidden
	}
	return s.unrestricted(ctx, wid)
}
func (s *UploadStore) Audit(ctx context.Context, actor kernel.Actor, wid, id, action string) error {
	if s.audit == nil {
		return kernel.ErrInvalid
	}
	return s.audit(ctx, actor, wid, id, action)
}
func (s *UploadStore) InsertUpload(ctx context.Context, in filevault.UploadCreation) error {
	if _, err := s.tx.ExecContext(ctx, "INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,$4,$5)", in.FileID, in.WorkspaceID, in.UserID, in.Input.Name, in.CreatedAt); err != nil {
		return err
	}
	if _, err := s.tx.ExecContext(ctx, "INSERT INTO file_versions(id,workspace_id,file_id,state,policy_version,created_at) VALUES($1,$2,$3,'pending','dev-media-v1',$4)", in.VersionID, in.WorkspaceID, in.FileID, in.CreatedAt); err != nil {
		return err
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO upload_sessions(id,workspace_id,file_id,version_id,user_id,idempotency_key,payload_hash,content_type,rights_basis,expected_sha256,expected_bytes,state,expires_at,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'awaiting_upload',$12,$13)`, in.ID, in.WorkspaceID, in.FileID, in.VersionID, in.UserID, in.Key, in.Fingerprint, in.Input.ContentType, in.Input.RightsBasis, in.Input.SHA256, in.Input.ByteSize, in.ExpiresAt, in.CreatedAt)
	return err
}
func (s *UploadStore) ReceiveUpload(ctx context.Context, id, key string) error {
	_, err := s.tx.ExecContext(ctx, "UPDATE upload_sessions SET staging_key=$1,state='uploaded',failure_code=NULL WHERE id=$2", key, id)
	return err
}
func (s *UploadStore) ResetVersion(ctx context.Context, id string) error {
	_, err := s.tx.ExecContext(ctx, "UPDATE file_versions SET state='pending',sha256=NULL,byte_size=NULL,media=NULL WHERE id=$1", id)
	return err
}
func (s *UploadStore) StartValidation(ctx context.Context, id, version, token string, until time.Time) error {
	if _, err := s.tx.ExecContext(ctx, "UPDATE upload_sessions SET state='validating',validation_token=$1,lease_until=$2,failure_code=NULL WHERE id=$3", token, until, id); err != nil {
		return err
	}
	_, err := s.tx.ExecContext(ctx, "UPDATE file_versions SET state='validating' WHERE id=$1", version)
	return err
}
func (s *UploadStore) SaveVersion(ctx context.Context, id string, result filevault.VersionResult) error {
	var media any
	if result.Media != nil {
		encoded, err := json.Marshal(result.Media)
		if err != nil {
			return err
		}
		media = encoded
	}
	_, err := s.tx.ExecContext(ctx, "UPDATE file_versions SET state=$1,sha256=$2,byte_size=$3,media=$4 WHERE id=$5", result.State, result.SHA256, result.ByteSize, media, id)
	return err
}
func (s *UploadStore) SaveReplica(ctx context.Context, in filevault.ReplicaRecord) error {
	var backend, bucket, region any
	if in.Location.Provider != "local-development" {
		backend, bucket, region = in.Location.BackendID, in.Location.Bucket, in.Location.Region
	}
	_, err := s.tx.ExecContext(ctx, "INSERT INTO file_replicas(id,workspace_id,version_id,provider,storage_key,sha256,byte_size,state,created_at,backend_id,storage_bucket,storage_region) VALUES($1,$2,$3,$4,$5,$6,$7,'ready',$8,$9,$10,$11)", in.ID, in.WorkspaceID, in.VersionID, in.Location.Provider, in.Location.Key, in.SHA256, in.ByteSize, in.CreatedAt, backend, bucket, region)
	return err
}
func (s *UploadStore) FinishValidation(ctx context.Context, id, state string, failure *string) error {
	_, err := s.tx.ExecContext(ctx, "UPDATE upload_sessions SET state=$1,validation_token=NULL,lease_until=NULL,failure_code=$2 WHERE id=$3", state, failure, id)
	return err
}

var _ filevault.UploadStore = (*UploadStore)(nil)
