package mediastore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/kernel"
)

// Only a real technical-axis outbox can wake task technical aggregation.
// Review, acceptance and quality notifications are not technical completion.
func (s *Store) TaskOutcomeTechnicalResult(ctx context.Context, wid, event string) (string, error) {
	var result string
	err := s.tx.QueryRowContext(ctx, `SELECT e.technical_result_id::text FROM work_version_assessment_outbox o JOIN work_version_assessment_events e ON e.workspace_id=o.workspace_id AND e.id=o.event_id WHERE o.workspace_id=$1 AND o.event_id=$2 AND o.stream='technical'`, wid, event).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) {
		err = kernel.ErrNotFound
	}
	return result, err
}
