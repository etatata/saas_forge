package facts

import (
	"context"
	"encoding/json"
)

type DraftMention struct {
	Name          string
	SchemaVersion int
	Data          json.RawMessage
}

type DraftMentionStore interface {
	FindDraftMention(context.Context, string, string, string, string) (DraftMention, bool, error)
}
