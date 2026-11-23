package creationstore

import (
	"context"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"time"
)

func (s *Store) appendEvent(ctx context.Context, wid, task, kind string, details json.RawMessage, now time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_task_events(id,workspace_id,video_task_id,kind,occurred_at,recorded_at,details) VALUES($1,$2,$3,$4,$5,$5,$6)`, identity.NewID(), wid, task, kind, now, details)
	return err
}
