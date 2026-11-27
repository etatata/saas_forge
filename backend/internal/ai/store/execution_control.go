package aistore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"saasforge.local/backend/internal/ai"
)

func (s *Store) ControlNow(ctx context.Context) (time.Time, error) {
	var now time.Time
	e := s.tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now)
	return now.UTC(), e
}
func (s *Store) LockExecutionControlPolicy(ctx context.Context, b ai.ExecutionBudgetPolicy, p ai.ExecutionControlPolicy) (ai.ExecutionControlPolicy, error) {
	_, e := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ai-account:"+b.Provider+":"+b.AccountRef+":"+b.Region)
	if e != nil {
		return p, e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO ai_execution_control_accounts(provider,account_ref,region,account_slots,queue_limit,workspace_slots) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, b.Provider, b.AccountRef, b.Region, b.AccountSlots, p.QueueLimit, p.WorkspaceSlots)
	if e != nil {
		return p, e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO ai_execution_control_policies(reference,provider,account_ref,region,version,queue_limit,workspace_slots,max_attempts,max_checks,queue_wait_us,external_wait_us,risk_wait_us,backoff_initial_us,backoff_max_us) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT DO NOTHING`, b.Reference, b.Provider, b.AccountRef, b.Region, p.Version, p.QueueLimit, p.WorkspaceSlots, p.MaxAttempts, p.MaxChecks, p.QueueWait.Microseconds(), p.ExternalWait.Microseconds(), p.RiskWait.Microseconds(), p.BackoffInitial.Microseconds(), p.BackoffMax.Microseconds())
	if e != nil {
		return p, e
	}
	return s.ReadExecutionControlPolicy(ctx, b.Reference)
}
func (s *Store) ReadExecutionControlPolicy(ctx context.Context, reference string) (ai.ExecutionControlPolicy, error) {
	var out ai.ExecutionControlPolicy
	var queue, external, risk, initial, max int64
	e := s.tx.QueryRowContext(ctx, `SELECT version,queue_limit,workspace_slots,max_attempts,max_checks,queue_wait_us,external_wait_us,risk_wait_us,backoff_initial_us,backoff_max_us FROM ai_execution_control_policies WHERE reference=$1`, reference).Scan(&out.Version, &out.QueueLimit, &out.WorkspaceSlots, &out.MaxAttempts, &out.MaxChecks, &queue, &external, &risk, &initial, &max)
	out.QueueWait = time.Duration(queue) * time.Microsecond
	out.ExternalWait = time.Duration(external) * time.Microsecond
	out.RiskWait = time.Duration(risk) * time.Microsecond
	out.BackoffInitial = time.Duration(initial) * time.Microsecond
	out.BackoffMax = time.Duration(max) * time.Microsecond
	return out, e
}
func (s *Store) LoadExecutionTicket(ctx context.Context, wid, id string) (ai.ExecutionTicket, bool, error) {
	var t ai.ExecutionTicket
	var admitted, next sql.NullTime
	e := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,attempt_id::text,item_key,query_supported,budget_reference,enqueued_at,admitted_at,next_check_at,queue_checks,query_checks,cancel_requested,business_timed_out,close_reason FROM ai_execution_control_status WHERE workspace_id=$1 AND attempt_id=$2`, wid, id).Scan(&t.WorkspaceID, &t.AttemptID, &t.ItemKey, &t.QuerySupported, &t.Reference, &t.EnqueuedAt, &admitted, &next, &t.QueueChecks, &t.QueryChecks, &t.CancelRequested, &t.BusinessTimedOut, &t.CloseReason)
	if errors.Is(e, sql.ErrNoRows) {
		return t, false, nil
	}
	t.EnqueuedAt = t.EnqueuedAt.UTC()
	if admitted.Valid {
		t.AdmittedAt = admitted.Time.UTC()
	}
	if next.Valid {
		t.NextCheckAt = next.Time.UTC()
	}
	return t, e == nil, e
}
func (s *Store) InsertExecutionTicket(ctx context.Context, t ai.ExecutionTicket) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO ai_execution_control_entries(workspace_id,attempt_id,budget_reference,item_key,query_supported,enqueued_at) VALUES($1,$2,$3,$4,$5,$6)`, t.WorkspaceID, t.AttemptID, t.Reference, t.ItemKey, t.QuerySupported, t.EnqueuedAt)
	return identityError(e)
}
func (s *Store) ExecutionItemSubmissions(ctx context.Context, a ai.Attempt, item string) (int64, bool, error) {
	var n int64
	var closed bool
	e := s.tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE admitted_at IS NOT NULL),COALESCE(bool_or(close_reason<>''),false) FROM ai_execution_control_status WHERE workspace_id=$1 AND billing_unit_id=$2 AND capability_code=$3 AND item_key=$4 AND attempt_id<>$5`, a.WorkspaceID, a.UnitID, a.Selection.CapabilityCode, item, a.ID).Scan(&n, &closed)
	return n, closed, e
}

func (s *Store) ReadExecutionControlQueue(ctx context.Context, b ai.ExecutionBudgetPolicy, p ai.ExecutionControlPolicy, now time.Time) (ai.ExecutionQueueState, error) {
	q := ai.ExecutionQueueState{AccountSlots: b.AccountSlots, WorkspaceActive: map[string]int{}}
	var e error
	q.Active, q.Unknown, e = s.AccountExecutionOccupancy(ctx, b.Provider, b.AccountRef, b.Region)
	if e != nil {
		return q, e
	}
	rows, e := s.tx.QueryContext(ctx, `SELECT workspace_id::text,count(*) FROM ai_execution_active_attempts($1,$2,$3) GROUP BY workspace_id`, b.Provider, b.AccountRef, b.Region)
	if e != nil {
		return q, e
	}
	for rows.Next() {
		var wid string
		var count int
		if e = rows.Scan(&wid, &count); e != nil {
			rows.Close()
			return q, e
		}
		q.WorkspaceActive[wid] = count
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return q, e
	}
	rows, e = s.tx.QueryContext(ctx, `SELECT x.workspace_id::text,x.attempt_id::text,x.enqueued_at,x.next_check_at,COALESCE((SELECT max(y.last_turn) FROM ai_execution_control_status y WHERE y.provider=x.provider AND y.account_ref=x.account_ref AND y.region=x.region AND y.workspace_id=x.workspace_id),0),x.enqueued_at+x.queue_wait_us*interval '1 microsecond' FROM ai_execution_control_status x WHERE x.provider=$1 AND x.account_ref=$2 AND x.region=$3 AND x.admitted_at IS NULL AND x.close_reason='' AND NOT x.cancel_requested AND x.queue_checks<x.max_checks AND NOT EXISTS(SELECT 1 FROM ai_execution_control_status z WHERE z.workspace_id=x.workspace_id AND z.billing_unit_id=x.billing_unit_id AND z.capability_code=x.capability_code AND z.item_key=x.item_key AND z.close_reason<>'') AND x.enqueued_at+x.queue_wait_us*interval '1 microsecond'>$4 AND (SELECT count(*) FROM ai_execution_control_status y WHERE y.workspace_id=x.workspace_id AND y.billing_unit_id=x.billing_unit_id AND y.capability_code=x.capability_code AND y.item_key=x.item_key AND y.admitted_at IS NOT NULL)<x.max_attempts ORDER BY x.enqueued_at,x.attempt_id LIMIT $5`, b.Provider, b.AccountRef, b.Region, now, p.QueueLimit+1)
	if e != nil {
		return q, e
	}
	defer rows.Close()
	for rows.Next() {
		var c ai.ExecutionCandidate
		var next sql.NullTime
		if e = rows.Scan(&c.WorkspaceID, &c.AttemptID, &c.EnqueuedAt, &next, &c.LastTurn, &c.ExpiresAt); e != nil {
			return q, e
		}
		c.EnqueuedAt = c.EnqueuedAt.UTC()
		c.ExpiresAt = c.ExpiresAt.UTC()
		if next.Valid {
			c.NextCheckAt = next.Time.UTC()
		}
		q.Candidates = append(q.Candidates, c)
	}
	return q, rows.Err()
}
func (s *Store) FindExecutionControlEvent(ctx context.Context, id string) (ai.ExecutionControlEvent, bool, error) {
	var e ai.ExecutionControlEvent
	var next sql.NullTime
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,workspace_id::text,attempt_id::text,kind,operation,micros,ordinal,occurred_at,next_check_at FROM ai_execution_control_events WHERE id=$1`, id).Scan(&e.ID, &e.WorkspaceID, &e.AttemptID, &e.Kind, &e.Operation, &e.Micros, &e.Ordinal, &e.At, &next)
	if errors.Is(err, sql.ErrNoRows) {
		return e, false, nil
	}
	e.At = e.At.UTC()
	if next.Valid {
		e.NextCheckAt = next.Time.UTC()
	}
	return e, err == nil, err
}
func (s *Store) AppendExecutionControlEvent(ctx context.Context, e ai.ExecutionControlEvent) error {
	var next any
	if !e.NextCheckAt.IsZero() {
		next = e.NextCheckAt
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO ai_execution_control_events(id,workspace_id,attempt_id,kind,operation,micros,occurred_at,next_check_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, e.ID, e.WorkspaceID, e.AttemptID, e.Kind, e.Operation, e.Micros, e.At, next)
	return identityError(err)
}

var _ ai.ExecutionControlStore = (*Store)(nil)
