package aireadmodel

import (
	"context"
	"database/sql"
	"errors"

	"saasforge.local/backend/internal/ai"
)

func (s *callQueries) SubmittedAttempt(ctx context.Context, workspaceID, attemptID string) (ai.SubmittedAttemptSummary, bool, error) {
	var attempt ai.SubmittedAttemptSummary
	err := s.tx.QueryRowContext(ctx, `SELECT a.id::text,a.workspace_id::text,a.run_id::text,a.job_id::text,
		a.provider,a.model,a.capability_code,a.attempt_number,a.billing_unit_id::text,s.state,transport.started_at
		FROM ai_attempts a
		JOIN LATERAL (
			SELECT state
			FROM ai_task_submission_sources
			WHERE workspace_id=a.workspace_id AND attempt_id=a.id
			ORDER BY sequence DESC LIMIT 1
		) s ON true
		LEFT JOIN LATERAL (
			SELECT transport_started_at AS started_at FROM ai_attempt_evidence
			WHERE workspace_id=a.workspace_id AND attempt_id=a.id AND direction='response'
			AND transport_started_at IS NOT NULL
			AND (transport_state='response_received' OR (transport_state='transport_failed' AND provider_wait_state='pending'))
			ORDER BY sequence LIMIT 1
		) transport ON true
		WHERE a.id=$1 AND a.workspace_id=COALESCE(NULLIF($2,'')::uuid,a.workspace_id)`, attemptID, workspaceID).
		Scan(&attempt.ID, &attempt.WorkspaceID, &attempt.RunID, &attempt.JobID, &attempt.Provider, &attempt.Model,
			&attempt.Capability, &attempt.Number, &attempt.BillingUnitID, &attempt.Status, &attempt.SubmittedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ai.SubmittedAttemptSummary{}, false, nil
	}
	if attempt.SubmittedAt != nil {
		at := attempt.SubmittedAt.UTC()
		attempt.SubmittedAt = &at
	}
	return attempt, err == nil, err
}
