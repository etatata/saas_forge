package filevaultstore

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/filevault"
	"saasforge.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"math"
)

// RequireStoryboardFile only reads verified metadata under the caller's tx;
// bytes are never read while holding project/wallet locks.
func (s *Store) RequireStoryboardFile(ctx context.Context, wid, version, kind string, requiredMs int64) error {
	return s.requireStoryboardFile(ctx, wid, version, kind, requiredMs, "")
}

// RequireStoryboardAudio also verifies the bytes frozen in a schema-2 timeline.
func (s *Store) RequireStoryboardAudio(ctx context.Context, wid, version, sha string, requiredMs int64) error {
	if sha == "" {
		return kernel.ErrInvalid
	}
	return s.requireStoryboardFile(ctx, wid, version, "audio", requiredMs, sha)
}

func (s *Store) requireStoryboardFile(ctx context.Context, wid, version, kind string, requiredMs int64, expectedSHA string) error {
	var raw []byte
	var sha sql.NullString
	e := s.tx.QueryRowContext(ctx, `SELECT media,sha256 FROM file_versions WHERE workspace_id=$1 AND id=$2 AND state='ready' FOR SHARE`, wid, version).Scan(&raw, &sha)
	if errors.Is(e, sql.ErrNoRows) {
		return kernel.ErrNotFound
	}
	if e != nil {
		return e
	}
	if expectedSHA != "" && (!sha.Valid || expectedSHA != sha.String) {
		return kernel.ErrConflict
	}
	var media filevault.Media
	if json.Unmarshal(raw, &media) != nil || media.Kind != kind {
		return kernel.ErrInvalid
	}
	if kind == "audio" && (math.IsNaN(media.DurationSeconds) || math.IsInf(media.DurationSeconds, 0) || media.DurationSeconds*1000 < float64(requiredMs)) {
		return kernel.ErrInvalid
	}
	return nil
}
