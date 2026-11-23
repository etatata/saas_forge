package creation

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/identity"
)

type inputCursor struct {
	Workspace string    `json:"workspace"`
	User      string    `json:"user"`
	UpdatedAt time.Time `json:"updatedAt"`
	ID        string    `json:"id"`
}

func (s *Service) ListInputs(ctx context.Context, session identity.Session, wid, cursor string, limit int) (InputDraftPage, error) {
	out := InputDraftPage{Items: []InputDraftMetadata{}}
	if limit < 1 || limit > 50 || len(cursor) > 1024 {
		return out, identity.ErrInvalid
	}
	var after inputCursor
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(raw, &after) != nil || after.Workspace != wid || after.User != session.UserID || after.UpdatedAt.IsZero() || !draftID.MatchString(after.ID) {
			return out, identity.ErrInvalid
		}
	}
	if !s.inputsEnabled() {
		return out, ErrUnavailable
	}
	err := s.withInputs(ctx, session, wid, func(store InputStore) error {
		var position *InputPosition
		if cursor != "" {
			position = &InputPosition{UpdatedAt: after.UpdatedAt, ID: after.ID}
		}
		var err error
		out.Items, err = store.ListInputMetadata(ctx, wid, session.UserID, position, limit+1)
		if err != nil {
			return err
		}
		if len(out.Items) > limit {
			out.Items = out.Items[:limit]
			last := out.Items[len(out.Items)-1]
			raw, _ := json.Marshal(inputCursor{Workspace: wid, User: session.UserID, UpdatedAt: last.UpdatedAt, ID: last.ID})
			next := base64.RawURLEncoding.EncodeToString(raw)
			out.NextCursor = &next
		}
		return nil
	})
	return out, err
}
