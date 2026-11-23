package creation

import (
	"context"
	"crypto/sha256"
	"dianying.local/backend/internal/identity"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"time"
	"unicode/utf8"
)

type projectCursor struct{ Workspace, Created, ID, Filter string }

func (s *Service) ListProjectIDs(ctx context.Context, store ProjectStore, wid, query, cursor string, limit int) ([]string, *string, error) {
	const table, kind = "projects", ""
	if limit < 1 || limit > 100 || !utf8.ValidString(query) || len([]rune(query)) > 255 {
		return nil, nil, identity.ErrInvalid
	}
	b, _ := json.Marshal([]string{table, kind, query})
	digest := sha256.Sum256(b)
	fingerprint := hex.EncodeToString(digest[:])
	var after projectCursor
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(cursor) > 1024 || json.Unmarshal(raw, &after) != nil || after.Workspace != wid || after.Filter != fingerprint || !projectID.MatchString(after.ID) {
			return nil, nil, identity.ErrInvalid
		}
		if _, err := time.Parse(time.RFC3339Nano, after.Created); err != nil {
			return nil, nil, identity.ErrInvalid
		}
	}
	var position *ProjectPosition
	if cursor != "" {
		stamp, _ := time.Parse(time.RFC3339Nano, after.Created)
		position = &ProjectPosition{ID: after.ID, CreatedAt: stamp}
	}
	rows, err := store.ListProjects(ctx, wid, query, position, limit+1)
	if err != nil {
		return nil, nil, err
	}
	positions := []projectCursor{}
	for _, row := range rows {
		positions = append(positions, projectCursor{Workspace: wid, ID: row.ID, Created: row.CreatedAt.UTC().Format(time.RFC3339Nano), Filter: fingerprint})
	}
	var next *string
	if len(positions) > limit {
		positions = positions[:limit]
		raw, _ := json.Marshal(positions[len(positions)-1])
		value := base64.RawURLEncoding.EncodeToString(raw)
		next = &value
	}
	ids := []string{}
	for _, p := range positions {
		ids = append(ids, p.ID)
	}
	return ids, next, nil
}
