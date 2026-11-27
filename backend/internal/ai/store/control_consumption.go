package aistore

import (
	"context"
	"database/sql"
	"errors"

	"saasforge.local/backend/internal/ai"
	"saasforge.local/backend/internal/kernel"
)

// Workflow provenance is read only through its owner-maintained identity views.
// The original task/funding filters, ordering and scan bounds stay in this port.
func (s *Store) ControlOrigin(ctx context.Context, wid, id string) (ai.ExecutionControlOrigin, error) {
	var o ai.ExecutionControlOrigin
	var job string
	var number int64
	e := s.tx.QueryRowContext(ctx, `SELECT a.job_id::text,a.attempt_number,r.project_id::text,r.video_task_id::text,r.request_id::text,t.budget_reference,t.item_key FROM ai_attempts a JOIN ai_execution_control_entries t ON t.workspace_id=a.workspace_id AND t.attempt_id=a.id JOIN workflow_ai_control_job_sources j ON j.workspace_id=a.workspace_id AND j.id=a.job_id AND j.run_id=a.run_id JOIN workflow_ai_control_run_sources r ON r.workspace_id=j.workspace_id AND r.id=j.run_id WHERE a.workspace_id=$1 AND a.id=$2 AND r.workflow_type='marketing_video'`, wid, id).Scan(&job, &number, &o.ProjectID, &o.TaskID, &o.RequestID, &o.Reference, &o.ItemKey)
	if errors.Is(e, sql.ErrNoRows) {
		return o, kernel.ErrNotFound
	}
	if e != nil {
		return o, e
	}
	var found bool
	o.Attempt, found, e = s.FindAttempt(ctx, wid, job, number)
	if e == nil && (!found || o.Attempt.ID != id) {
		e = kernel.ErrConflict
	}
	return o, e
}
func (s *Store) ListPendingTaskControls(ctx context.Context, wid, task, reference string) ([]ai.ExecutionControlOrigin, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT x.attempt_id::text FROM ai_execution_control_status x JOIN ai_attempts a ON a.workspace_id=x.workspace_id AND a.id=x.attempt_id JOIN workflow_ai_control_run_sources r ON r.workspace_id=a.workspace_id AND r.id=a.run_id WHERE x.workspace_id=$1 AND r.video_task_id=$2 AND x.budget_reference=$3 AND x.close_reason='' AND (x.native_state IN ('','submitting','accepted','unknown') OR (x.cancel_requested AND r.funding_kind='platform_repair' AND x.native_state IN ('succeeded','failed','rejected')) OR x.native_observed_at>=x.admitted_at+x.risk_wait_us*interval '1 microsecond' OR (NOT x.business_timed_out AND x.native_observed_at>=x.admitted_at+x.external_wait_us*interval '1 microsecond')) ORDER BY x.enqueued_at,x.attempt_id LIMIT 1001`, wid, task, reference)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if len(ids) > 1000 {
		return nil, kernel.ErrConflict
	}
	out := []ai.ExecutionControlOrigin{}
	for _, id := range ids {
		o, e := s.ControlOrigin(ctx, wid, id)
		if e != nil {
			return nil, e
		}
		out = append(out, o)
	}
	return out, nil
}
func (s *Store) ControlClosure(ctx context.Context, wid, id string) (ai.ExecutionControlClosure, error) {
	var c ai.ExecutionControlClosure
	var attempt string
	e := s.tx.QueryRowContext(ctx, `SELECT attempt_id::text,kind,occurred_at FROM ai_execution_control_outbox WHERE workspace_id=$1 AND event_id=$2 AND kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed')`, wid, id).Scan(&attempt, &c.Kind, &c.At)
	if errors.Is(e, sql.ErrNoRows) {
		return c, kernel.ErrNotFound
	}
	if e != nil {
		return c, e
	}
	c.ID = id
	c.At = c.At.UTC()
	c.Origin, e = s.ControlOrigin(ctx, wid, attempt)
	return c, e
}
func (s *Store) ListPendingControlClosures(ctx context.Context, wid, task, reference, consumer string) ([]ai.ExecutionControlClosure, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT o.event_id::text FROM ai_execution_control_outbox o JOIN ai_execution_control_events e ON e.id=o.event_id JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id JOIN workflow_ai_control_run_sources r ON r.workspace_id=a.workspace_id AND r.id=a.run_id JOIN workflow_ai_control_job_sources j ON j.workspace_id=a.workspace_id AND j.id=a.job_id JOIN ai_execution_control_entries t ON t.workspace_id=a.workspace_id AND t.attempt_id=a.id WHERE o.workspace_id=$1 AND r.video_task_id=$2 AND t.budget_reference=$3 AND r.funding_kind='quote' AND COALESCE(to_jsonb(j)->>'kind','') NOT IN ('marketing_regeneration','regeneration_keyframe') AND a.attempt_number=1 AND o.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed') AND NOT EXISTS(SELECT 1 FROM ai_execution_control_consumptions c WHERE c.event_id=o.event_id AND c.consumer=$4) ORDER BY e.ordinal LIMIT 1001`, wid, task, reference, consumer)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if len(ids) > 1000 {
		return nil, kernel.ErrConflict
	}
	out := []ai.ExecutionControlClosure{}
	for _, id := range ids {
		c, e := s.ControlClosure(ctx, wid, id)
		if e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, nil
}

// A normal M1 capability line is one confirmed charging range. Independent
// operator attempt #2 cannot close that range or trigger merchant effects.
func (s *Store) ControlLineClosure(ctx context.Context, wid, unit, capability string) (string, error) {
	var id string
	e := s.tx.QueryRowContext(ctx, `SELECT o.event_id::text FROM ai_execution_control_outbox o JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id JOIN ai_execution_control_events e ON e.id=o.event_id JOIN workflow_ai_control_run_sources r ON r.workspace_id=a.workspace_id AND r.id=a.run_id JOIN workflow_ai_control_job_sources j ON j.workspace_id=a.workspace_id AND j.id=a.job_id WHERE a.workspace_id=$1 AND a.billing_unit_id=$2 AND a.capability_code=$3 AND a.attempt_number=1 AND r.funding_kind='quote' AND COALESCE(to_jsonb(j)->>'kind','') NOT IN ('marketing_regeneration','regeneration_keyframe') AND o.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed') ORDER BY e.ordinal LIMIT 1`, wid, unit, capability).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return "", nil
	}
	return id, e
}

// ControlAttemptClosure follows the target's immutable funding identity. Repair
// output never inherits a closure from the original line or another repair run.
func (s *Store) ControlAttemptClosure(ctx context.Context, wid, attempt string) (string, error) {
	var id string
	e := s.tx.QueryRowContext(ctx, `SELECT o.event_id::text
 FROM ai_attempts target JOIN workflow_ai_control_run_sources target_run ON target_run.workspace_id=target.workspace_id AND target_run.id=target.run_id
 JOIN ai_attempts a ON a.workspace_id=target.workspace_id AND a.billing_unit_id=target.billing_unit_id AND a.capability_code=target.capability_code AND a.attempt_number=1
 JOIN workflow_ai_control_run_sources source_run ON source_run.workspace_id=a.workspace_id AND source_run.id=a.run_id
 JOIN workflow_ai_control_job_sources target_job ON target_job.workspace_id=target.workspace_id AND target_job.id=target.job_id
 JOIN workflow_ai_control_job_sources source_job ON source_job.workspace_id=a.workspace_id AND source_job.id=a.job_id
 JOIN ai_execution_control_outbox o ON o.workspace_id=a.workspace_id AND o.attempt_id=a.id
 JOIN ai_execution_control_events e ON e.id=o.event_id
 WHERE target.workspace_id=$1 AND target.id=$2 AND target.attempt_number=1
 AND source_run.funding_kind=target_run.funding_kind
 AND (target_run.funding_kind='quote' OR (source_run.id=target_run.id AND source_run.repair_id=target_run.repair_id))
 AND (a.id=target.id OR (
   COALESCE(to_jsonb(source_job)->>'kind','') NOT IN ('marketing_regeneration','regeneration_keyframe')
   AND COALESCE(to_jsonb(target_job)->>'kind','') NOT IN ('marketing_regeneration','regeneration_keyframe')
 ))
 AND o.kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed') ORDER BY e.ordinal LIMIT 1`, wid, attempt).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return "", nil
	}
	return id, e
}

func (s *Store) ConsumeControlClosure(ctx context.Context, c ai.ExecutionControlConsumption) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO ai_execution_control_consumptions(workspace_id,attempt_id,event_id,consumer,unit_id,line_key,effect_id) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(event_id,consumer) DO NOTHING`, c.WorkspaceID, c.AttemptID, c.EventID, c.Consumer, c.UnitID, c.LineKey, c.EffectID)
	return e
}
func (s *Store) LockExecutionAccount(ctx context.Context, provider, account, region string) error {
	_, e := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ai-account:"+provider+":"+account+":"+region)
	return e
}

// Read only the already authorized policy, including its existing immutable
// amendments. Maintenance never changes config or grants additional HTTP calls.
func (s *Store) ReadExecutionBudgetPolicy(ctx context.Context, reference string) (ai.ExecutionBudgetPolicy, error) {
	var p ai.ExecutionBudgetPolicy
	e := s.tx.QueryRowContext(ctx, `SELECT b.reference,b.limit_micros,b.initial_micros,COALESCE((SELECT max(a.max_calls) FROM ai_execution_budget_amendments a WHERE a.budget_reference=b.reference),b.max_calls),b.initial_calls,b.account_slots,b.provider,b.account_ref,b.region,b.profile_digest FROM ai_execution_budgets b WHERE b.reference=$1`, reference).Scan(&p.Reference, &p.LimitMicros, &p.InitialMicros, &p.MaxCalls, &p.InitialCalls, &p.AccountSlots, &p.Provider, &p.AccountRef, &p.Region, &p.ProfileDigest)
	return p, e
}
func (s *Store) ListTaskControlSignals(ctx context.Context, wid, task, reference string) ([]ai.ExecutionControlClosure, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT o.event_id::text,o.attempt_id::text,o.kind,o.occurred_at FROM ai_execution_control_outbox o JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id JOIN workflow_ai_control_run_sources r ON r.workspace_id=a.workspace_id AND r.id=a.run_id JOIN ai_execution_control_entries t ON t.workspace_id=a.workspace_id AND t.attempt_id=a.id JOIN ai_execution_control_events e ON e.id=o.event_id WHERE o.workspace_id=$1 AND r.video_task_id=$2 AND t.budget_reference=$3 AND a.attempt_number=1 ORDER BY e.ordinal LIMIT 1001`, wid, task, reference)
	if e != nil {
		return nil, e
	}
	type entry struct {
		c       ai.ExecutionControlClosure
		attempt string
	}
	entries := []entry{}
	for rows.Next() {
		var x entry
		if e = rows.Scan(&x.c.ID, &x.attempt, &x.c.Kind, &x.c.At); e != nil {
			rows.Close()
			return nil, e
		}
		entries = append(entries, x)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if len(entries) > 1000 {
		return nil, kernel.ErrConflict
	}
	out := []ai.ExecutionControlClosure{}
	for _, x := range entries {
		x.c.At = x.c.At.UTC()
		x.c.Origin, e = s.ControlOrigin(ctx, wid, x.attempt)
		if e != nil {
			return nil, e
		}
		out = append(out, x.c)
	}
	return out, nil
}
func (s *Store) UnitCapabilityStarted(ctx context.Context, wid, unit, capability string) (bool, error) {
	var started bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_attempts WHERE workspace_id=$1 AND billing_unit_id=$2 AND capability_code=$3)`, wid, unit, capability).Scan(&started)
	return started, e
}

// NativeSettlementCandidates returns original native submissions that could
// still produce a chargeable result. Creation owns their consumption facts.
func (s *Store) NativeSettlementCandidates(ctx context.Context, wid, unit, capability string) (map[string]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT a.job_id::text,a.id::text
 FROM ai_attempts a JOIN workflow_ai_control_run_sources run ON run.workspace_id=a.workspace_id AND run.id=a.run_id
 LEFT JOIN LATERAL (SELECT state FROM ai_submission_observations o
  WHERE o.workspace_id=a.workspace_id AND o.attempt_id=a.id ORDER BY sequence DESC LIMIT 1) observation ON true
 WHERE a.workspace_id=$1 AND a.billing_unit_id=$2 AND a.capability_code=$3 AND a.attempt_number=1 AND run.funding_kind='quote'
 AND (observation.state IN ('submitting','unknown','accepted','succeeded') OR (observation.state IS NULL AND EXISTS(
  SELECT 1 FROM ai_attempt_external_ids ext WHERE ext.workspace_id=a.workspace_id AND ext.attempt_id=a.id)))
 ORDER BY a.job_id LIMIT 1001`, wid, unit, capability)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var job, attempt string
		if err = rows.Scan(&job, &attempt); err != nil {
			return nil, err
		}
		out[job] = attempt
	}
	if len(out) > 1000 {
		return nil, kernel.ErrConflict
	}
	return out, rows.Err()
}
