package creation

import (
	"context"
	"dianying.local/backend/internal/identity"
	"encoding/json"
)

// Draft preserves the former internal return type for callers during migration.
type Draft struct {
	ID, WorkspaceID, Mode string
	Revision              int64
	Content               json.RawMessage
}

// SaveDraft is retired: legacy rows are read-only and new input bodies require
// SaveInput's configured private storage. No caller can use a plaintext fallback.
func (s *Service) SaveDraft(context.Context, identity.Session, string, string, string, []byte, int64) (Draft, error) {
	return Draft{}, identity.ErrConflict
}
