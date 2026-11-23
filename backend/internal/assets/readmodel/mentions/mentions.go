package mentions

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/assets/facts"
)

type Store struct{ tx *sql.Tx }

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }

func (s *Store) FindDraftMention(ctx context.Context, wid, kind, id, version string) (facts.DraftMention, bool, error) {
	var out facts.DraftMention
	var err error
	if kind == "character" {
		err = s.tx.QueryRowContext(ctx, `SELECT name FROM asset_character_versions WHERE workspace_id=$1 AND character_id=$2 AND id=$3`, wid, id, version).Scan(&out.Name)
	} else {
		err = s.tx.QueryRowContext(ctx, `SELECT v.data,v.schema_version FROM asset_profile_versions v JOIN asset_profiles p ON p.workspace_id=v.workspace_id AND p.id=v.profile_id WHERE v.workspace_id=$1 AND v.profile_id=$2 AND v.id=$3 AND p.kind=$4`, wid, id, version, kind).Scan(&out.Data, &out.SchemaVersion)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return facts.DraftMention{}, false, nil
	}
	return out, err == nil, err
}

var _ facts.DraftMentionStore = (*Store)(nil)
