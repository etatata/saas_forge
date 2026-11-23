package assets

import (
	"context"
	"encoding/json"

	"dianying.local/backend/internal/assets/facts"
)

type DraftMentionStore = facts.DraftMentionStore

func ResolveDraftMention(ctx context.Context, store DraftMentionStore, wid, kind, id, version string) (string, bool, error) {
	if kind != "character" && !validProfileKind(kind) {
		return "", false, nil
	}
	if store == nil {
		return "", false, ErrUnavailable
	}
	fact, found, err := store.FindDraftMention(ctx, wid, kind, id, version)
	if err != nil {
		return "", false, err
	}
	if !found {
		return "", false, nil
	}
	if kind == "character" {
		return fact.Name, true, nil
	}
	if fact.SchemaVersion != 2 {
		return "", false, nil
	}
	var fields struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(fact.Data, &fields) != nil {
		return "", false, ErrUnavailable
	}
	return fields.Name, true, nil
}
