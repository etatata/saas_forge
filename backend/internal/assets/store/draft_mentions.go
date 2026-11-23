package assetsstore

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/assets/readmodel/mentions"
)

func DraftMentionQuery(ctx context.Context, tx *sql.Tx, wid, kind, id, version string) (string, bool, error) {
	return assets.ResolveDraftMention(ctx, mentions.New(tx), wid, kind, id, version)
}
