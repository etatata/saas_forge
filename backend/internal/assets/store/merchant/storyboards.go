package merchant

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/identity"
	"errors"
)

func (s *Store) StoryboardCharacterFiles(ctx context.Context, wid, id, version string) (string, *string, error) {
	var image string
	var voice sql.NullString
	e := s.tx.QueryRowContext(ctx, `SELECT v.image_file_version_id::text,v.voice_file_version_id::text FROM asset_character_versions v WHERE v.workspace_id=$1 AND v.character_id=$2 AND v.id=$3`, wid, id, version).Scan(&image, &voice)
	if errors.Is(e, sql.ErrNoRows) {
		return "", nil, identity.ErrNotFound
	}
	if e != nil {
		return "", nil, e
	}
	if voice.Valid {
		return image, &voice.String, nil
	}
	return image, nil, nil
}
