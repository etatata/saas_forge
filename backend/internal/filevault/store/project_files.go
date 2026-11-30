package filevaultstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"saasforge.local/backend/internal/filevault/port"
	files "saasforge.local/backend/internal/filevault/usecase"
)

type ProjectFiles struct {
	DB         *pgxpool.Pool
	LockPool   *pgxpool.Pool
	LockWriter func(context.Context, pgx.Tx, string, string) (bool, error)
}

const fileFields = `id::text,coalesce(display_name,purpose),coalesce(content_type,'application/octet-stream'),coalesce(content_bytes,0),
CASE WHEN logical_key IS NULL OR content_sha256 IS NULL THEN 'unverified' ELSE 'ready' END,coalesce(logical_key,''),coalesce(content_sha256,'')`

func readFile(row pgx.Row) (files.File, error) {
	var f files.File
	err := row.Scan(&f.ID, &f.Name, &f.ContentType, &f.Size, &f.Status, &f.Key, &f.SHA256)
	if errors.Is(err, pgx.ErrNoRows) {
		err = files.ErrNotFound
	}
	return f, err
}
func (p *ProjectFiles) Files(ctx context.Context, wid string) ([]files.File, error) {
	rows, err := p.DB.Query(ctx, "SELECT "+fileFields+" FROM storage_objects WHERE workspace_id=$1 AND private AND deleted_at IS NULL ORDER BY created_at DESC,id", wid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (files.File, error) { return readFile(r) })
}
func (p *ProjectFiles) File(ctx context.Context, wid, id string) (files.File, error) {
	return readFile(p.DB.QueryRow(ctx, "SELECT "+fileFields+" FROM storage_objects WHERE workspace_id=$1 AND id::text=$2 AND deleted_at IS NULL AND private", wid, id))
}
func (p *ProjectFiles) Tombstone(ctx context.Context, wid, id string) error {
	res, err := p.DB.Exec(ctx, "UPDATE storage_objects SET deleted_at=now() WHERE workspace_id=$1 AND id::text=$2 AND logical_key IS NOT NULL AND content_sha256 IS NOT NULL AND deleted_at IS NULL", wid, id)
	if err == nil && res.RowsAffected() != 1 {
		return files.ErrNotFound
	}
	return err
}

const uploadFields = `id::text,file_id::text,workspace_id::text,user_id::text,request_key,name,content_type,expected_bytes,expected_sha256,
mode,state,coalesce(gate_operation_id::text,''),storage_revision,provider_upload_id,parts,expires_at,staging_signed_until,staging_cleaned`

func readUpload(row pgx.Row) (files.Session, error) {
	var s files.Session
	var parts []byte
	err := row.Scan(&s.ID, &s.FileID, &s.Workspace, &s.User, &s.RequestKey, &s.Input.Name, &s.Input.ContentType, &s.Input.Size, &s.Input.SHA256, &s.Mode, &s.Status, &s.Operation, &s.Revision, &s.CloudUpload, &parts, &s.Expires, &s.StagingSignedUntil, &s.StagingCleaned)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, files.ErrNotFound
	}
	if err == nil {
		err = json.Unmarshal(parts, &s.Parts)
	}
	if s.Mode == "multipart" {
		s.PartSize = files.PartSize
	}
	return s, err
}

type uploadDB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (p *ProjectFiles) Save(ctx context.Context, s files.Session) (files.Session, error) {
	return SaveUpload(ctx, p.DB, s)
}
func SaveUpload(ctx context.Context, db uploadDB, s files.Session) (files.Session, error) {
	_, err := db.Exec(ctx, `INSERT INTO project_file_uploads(id,file_id,workspace_id,user_id,request_key,name,content_type,expected_bytes,expected_sha256,mode,state,gate_operation_id,storage_revision,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'uploading',$11,$12,$13) ON CONFLICT (workspace_id,user_id,request_key) DO NOTHING`, s.ID, s.FileID, s.Workspace, s.User, s.RequestKey, s.Input.Name, s.Input.ContentType, s.Input.Size, s.Input.SHA256, s.Mode, s.Operation, s.Revision, s.Expires)
	if err != nil {
		return s, err
	}
	return readUpload(db.QueryRow(ctx, "SELECT "+uploadFields+" FROM project_file_uploads WHERE workspace_id=$1 AND user_id=$2 AND request_key=$3", s.Workspace, s.User, s.RequestKey))
}
func (p *ProjectFiles) ByRequest(ctx context.Context, wid, uid, key string) (files.Session, error) {
	return readUpload(p.DB.QueryRow(ctx, "SELECT "+uploadFields+" FROM project_file_uploads WHERE workspace_id=$1 AND user_id=$2 AND request_key=$3", wid, uid, key))
}
func (p *ProjectFiles) Upload(ctx context.Context, wid, uid, id string) (files.Session, error) {
	return readUpload(p.DB.QueryRow(ctx, "SELECT "+uploadFields+" FROM project_file_uploads WHERE workspace_id=$1 AND user_id=$2 AND id::text=$3", wid, uid, id))
}
func (p *ProjectFiles) SetCloudUpload(ctx context.Context, id, remote string) error {
	_, err := p.DB.Exec(ctx, "UPDATE project_file_uploads SET provider_upload_id=$2 WHERE id=$1 AND state='uploading'", id, remote)
	return err
}
func (p *ProjectFiles) Transition(ctx context.Context, id, before, after string, parts []port.CompletedPart) error {
	encoded, err := json.Marshal(parts)
	if err != nil {
		return err
	}
	r, err := p.DB.Exec(ctx, "UPDATE project_file_uploads SET state=$3,parts=$4 WHERE id=$1 AND state=$2", id, before, after, encoded)
	if err == nil && r.RowsAffected() != 1 {
		return files.ErrConflict
	}
	return err
}
func (p *ProjectFiles) Publish(ctx context.Context, s files.Session) error {
	return pgx.BeginFunc(ctx, p.DB, func(tx pgx.Tx) error {
		if p.LockWriter == nil {
			return files.ErrWriterRevoked
		}
		authorized, err := p.LockWriter(ctx, tx, s.User, s.Workspace)
		if err != nil {
			return err
		}
		if !authorized {
			return files.ErrWriterRevoked
		}
		r, err := tx.Exec(ctx, "UPDATE project_file_uploads SET state='ready' WHERE id=$1 AND state='processing'", s.ID)
		if err != nil {
			return err
		}
		if r.RowsAffected() != 1 {
			return files.ErrConflict
		}
		_, err = tx.Exec(ctx, `INSERT INTO storage_objects(id,workspace_id,purpose,object_key,logical_key,version,display_name,content_type,content_sha256,content_bytes)
 VALUES ($1,$2,'attachment',$3,$3,'v1',$4,$5,$6,$7)`, s.FileID, s.Workspace, s.FileKey(), s.Input.Name, s.Input.ContentType, s.Input.SHA256, s.Input.Size)
		return err
	})
}
func (p *ProjectFiles) ClearOperation(ctx context.Context, id string) error {
	_, err := p.DB.Exec(ctx, "UPDATE project_file_uploads SET gate_operation_id=NULL WHERE id=$1", id)
	return err
}
func (p *ProjectFiles) Pending(ctx context.Context) ([]files.Session, error) {
	rows, err := p.DB.Query(ctx, "SELECT "+uploadFields+" FROM project_file_uploads WHERE gate_operation_id IS NOT NULL AND (state='processing' OR (state='uploading' AND expires_at<=now()) OR (state IN ('ready','cancelled','rejected') AND (staging_signed_until IS NULL OR staging_signed_until<=now()))) ORDER BY created_at LIMIT 64")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (files.Session, error) { return readUpload(r) })
}

// Serialize remote changes for one upload across instances without holding a SQL transaction during I/O.
func (p *ProjectFiles) WithUpload(ctx context.Context, key string, fn func() error) error {
	conn, err := p.LockPool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var locked bool
	err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1,3373))", key).Scan(&locked)
	if err != nil {
		return err
	}
	if !locked {
		return files.ErrConflict
	}
	defer func() {
		release, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := conn.Exec(release, "SELECT pg_advisory_unlock(hashtextextended($1,3373))", key); err != nil {
			_ = conn.Hijack().Close(release)
		}
	}()
	return fn()
}

func (p *ProjectFiles) RecordStagingSignature(ctx context.Context, id string, until time.Time) error {
	tag, err := p.DB.Exec(ctx, "UPDATE project_file_uploads SET staging_signed_until=greatest(staging_signed_until,$2) WHERE id=$1 AND state='uploading' AND expires_at>now()", id, until)
	if err == nil && tag.RowsAffected() != 1 {
		return files.ErrConflict
	}
	return err
}
func (p *ProjectFiles) MarkCleaned(ctx context.Context, id string) error {
	_, err := p.DB.Exec(ctx, "UPDATE project_file_uploads SET staging_cleaned=true WHERE id=$1", id)
	return err
}
