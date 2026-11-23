package billingstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/kernel"
)

type TaskWaitReleasePosition struct {
	OccurredAt time.Time
	EventID    string
}

type TaskWaitReleaseCandidate struct {
	WorkspaceID, ProjectID string
	TaskWaitReleasePosition
}

const taskWaitReleaseDue = ` FROM billing_task_wait_release_sources s LEFT JOIN billing_task_wait_release_progress p USING (expiry_event_id)
 WHERE (p.expiry_event_id IS NULL OR p.next_attempt_at<=statement_timestamp())`

func (s *Store) TaskWaitReleaseCandidates(ctx context.Context, after TaskWaitReleasePosition) ([]TaskWaitReleaseCandidate, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT s.workspace_id::text,s.project_id::text,s.expiry_event_id::text,s.occurred_at`+taskWaitReleaseDue+
		` AND ($2='' OR (s.occurred_at,s.expiry_event_id)>($1::timestamptz,NULLIF($2,'')::uuid))
 ORDER BY s.occurred_at,s.expiry_event_id::text LIMIT 16`, after.OccurredAt, after.EventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []TaskWaitReleaseCandidate
	for rows.Next() {
		var candidate TaskWaitReleaseCandidate
		if err := rows.Scan(&candidate.WorkspaceID, &candidate.ProjectID, &candidate.EventID, &candidate.OccurredAt); err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	return candidates, rows.Err()
}

func (s *Store) TaskWaitReleaseDue(ctx context.Context, event string) (bool, error) {
	var due bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1`+taskWaitReleaseDue+` AND s.expiry_event_id=$1)`, event).Scan(&due)
	return due, err
}

func (s *Store) TaskWaitReleaseCompleted(ctx context.Context, event string) (bool, error) {
	var completed bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_task_wait_release_progress WHERE expiry_event_id=$1 AND completed_at IS NOT NULL)`, event).Scan(&completed)
	return completed, err
}

func (s *Store) TaskWaitReleaseConsumed(ctx context.Context, wid, action string) (bool, error) {
	var consumed bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_units WHERE workspace_id=$1 AND quote_status='confirmed'
 AND scope->>'kind'='marketing_wait_recovery' AND scope#>>'{remainder,0,CloseActionID}'=$2)`, wid, action).Scan(&consumed)
	return consumed, err
}

func (s *Store) TryLockTaskWaitWallet(ctx context.Context, wid string) (bool, error) {
	var id string
	err := s.tx.QueryRowContext(ctx, `SELECT id::text FROM billing_wallets WHERE workspace_id=$1 FOR UPDATE SKIP LOCKED`, wid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) RecordTaskWaitReleaseProgress(ctx context.Context, event string, complete bool, retryAfter time.Duration, failureCode string) error {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO billing_task_wait_release_progress(expiry_event_id,next_attempt_at,completed_at,failure_code)
 VALUES($1,CASE WHEN NOT $2::boolean THEN clock_timestamp()+($3::bigint * interval '1 microsecond') END,
 CASE WHEN $2 THEN clock_timestamp() END,$4)
 ON CONFLICT(expiry_event_id) DO UPDATE SET next_attempt_at=EXCLUDED.next_attempt_at,completed_at=EXCLUDED.completed_at,
 failure_code=EXCLUDED.failure_code`, event, complete, max(1, retryAfter.Microseconds()), failureCode)
	return requireOne(result, err)
}

func (s *Store) WithReleaseSavepoint(ctx context.Context, release func() error) (error, error) {
	return database.WithSavepoint(ctx, s.tx, release)
}

func (s *Store) TaskWaitReleaseActionID(ctx context.Context, expiry, line string) (string, error) {
	var id string
	err := s.tx.QueryRowContext(ctx, `SELECT billing_task_wait_release_action_id($1,$2)::text`, expiry, line).Scan(&id)
	return id, err
}

func (s *Store) InsertTaskWaitRelease(ctx context.Context, wid, expiry, budget, unit, line, action string) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_task_wait_releases(action_id,workspace_id,expiry_event_id,budget_id,unit_id,line_key)
 VALUES($1,$2,$3,$4,$5,$6)`, action, wid, expiry, budget, unit, line)
	return err
}

func (s *Store) ReadTaskWaitRelease(ctx context.Context, wid, expiry, budget, unit, line string) (billing.SettlementReceipt, bool, error) {
	var r billing.SettlementReceipt
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT a.document FROM billing_task_wait_releases proof JOIN billing_settlement_actions a
 ON a.workspace_id=proof.workspace_id AND a.unit_id=proof.unit_id AND a.line_key=proof.line_key AND a.id=proof.action_id
 WHERE proof.workspace_id=$1 AND proof.expiry_event_id=$2 AND proof.budget_id=$3 AND proof.unit_id=$4 AND proof.line_key=$5`, wid, expiry, budget, unit, line).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	err = json.Unmarshal(raw, &r)
	return r, err == nil, err
}

func (s *Store) PaidPreviewVideoReleaseEvent(ctx context.Context, wid, budget, root string) (string, error) {
	var event sql.NullString
	err := s.tx.QueryRowContext(ctx, `SELECT billing_paid_preview_video_release_event($1,$2,$3)::text`, wid, budget, root).Scan(&event)
	if err != nil {
		return "", err
	}
	if !event.Valid {
		return "", kernel.ErrConflict
	}
	return event.String, nil
}
