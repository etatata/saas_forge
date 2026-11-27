package filevaultstore

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"saasforge.local/backend/internal/filevault"
	"saasforge.local/backend/internal/kernel"
)

type versionIdentityQueries struct{ tx *sql.Tx }

func NewVersionIdentityQueries(tx *sql.Tx) filevault.VersionIdentityQueries {
	return &versionIdentityQueries{tx: tx}
}

// ReadyVideoDurationMS exposes the decoded container duration for one exact
// ready version. It grants no object access and never looks up a newer version.
func ReadyVideoDurationMS(ctx context.Context, tx *sql.Tx, file filevault.ReadyFileVersion) (int64, error) {
	var seconds sql.NullFloat64
	err := tx.QueryRowContext(ctx, `SELECT (media->>'durationSeconds')::double precision
 FROM file_versions WHERE workspace_id=$1 AND file_id=$2 AND id=$3 AND sha256=$4 AND byte_size=$5
 AND state='ready' AND media->>'kind'='video'`, file.WorkspaceID, file.FileID, file.VersionID, file.SHA256, file.ByteSize).Scan(&seconds)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, kernel.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	ms := math.Round(seconds.Float64 * 1000)
	if !seconds.Valid || math.IsNaN(ms) || ms < 1 || ms > 600000 {
		return 0, kernel.ErrConflict
	}
	return int64(ms), nil
}
func (s *versionIdentityQueries) ReadyFileVersion(ctx context.Context, wid, file, version string) (filevault.ReadyFileVersion, error) {
	var out filevault.ReadyFileVersion
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,file_id::text,id::text,sha256,COALESCE(media->>'kind',''),byte_size FROM file_versions WHERE workspace_id=$1 AND file_id=$2 AND id=$3 AND state='ready'`, wid, file, version).Scan(&out.WorkspaceID, &out.FileID, &out.VersionID, &out.SHA256, &out.Kind, &out.ByteSize)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	return out, err
}

// ReadyVersion resolves an exact immutable version without accepting a client
// file identity. The same ready-state projection supplies both worker sources.
func ReadyVersion(ctx context.Context, tx *sql.Tx, wid, version string) (filevault.ReadyFileVersion, error) {
	var out filevault.ReadyFileVersion
	err := tx.QueryRowContext(ctx, `SELECT workspace_id::text,file_id::text,id::text,sha256,COALESCE(media->>'kind',''),byte_size FROM file_versions WHERE workspace_id=$1 AND id=$2 AND state='ready'`, wid, version).Scan(&out.WorkspaceID, &out.FileID, &out.VersionID, &out.SHA256, &out.Kind, &out.ByteSize)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	return out, err
}

// ReadyUploadedWAV resolves only a validated merchant upload with an exact
// version identity. It grants no access to the audio's bytes.
func ReadyUploadedWAV(ctx context.Context, tx *sql.Tx, wid, version string) (filevault.ReadyFileVersion, error) {
	var out filevault.ReadyFileVersion
	err := tx.QueryRowContext(ctx, `SELECT v.workspace_id::text,v.file_id::text,v.id::text,v.sha256,v.media->>'kind',v.byte_size
 FROM file_versions v WHERE v.workspace_id=$1 AND v.id=$2 AND v.state='ready'
 AND v.media->>'kind'='audio' AND v.media->>'contentType'='audio/wav'
 AND EXISTS (SELECT 1 FROM upload_sessions u WHERE u.workspace_id=v.workspace_id AND u.file_id=v.file_id AND u.version_id=v.id AND u.state='ready')`, wid, version).
		Scan(&out.WorkspaceID, &out.FileID, &out.VersionID, &out.SHA256, &out.Kind, &out.ByteSize)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	return out, err
}
