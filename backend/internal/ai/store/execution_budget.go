package aistore

import (
	"context"
	"database/sql"
	"errors"
	"saasforge.local/backend/internal/ai"
)

func (s *Store) LockExecutionBudget(ctx context.Context, p ai.ExecutionBudgetPolicy) (ai.ExecutionBudgetPolicy, ai.ExecutionBudgetUsage, error) {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO ai_execution_accounts(provider,account_ref,region,slots) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, p.Provider, p.AccountRef, p.Region, p.AccountSlots)
	if e != nil {
		return p, ai.ExecutionBudgetUsage{}, e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO ai_execution_budgets(reference,limit_micros,initial_micros,max_calls,initial_calls,account_slots,provider,account_ref,region,profile_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING`, p.Reference, p.LimitMicros, p.InitialMicros, p.MaxCalls, p.InitialCalls, p.AccountSlots, p.Provider, p.AccountRef, p.Region, p.ProfileDigest)
	if e != nil {
		return p, ai.ExecutionBudgetUsage{}, e
	}
	var saved ai.ExecutionBudgetPolicy
	e = s.tx.QueryRowContext(ctx, `SELECT reference,limit_micros,initial_micros,max_calls,initial_calls,account_slots,provider,account_ref,region,profile_digest FROM ai_execution_budgets WHERE reference=$1 FOR UPDATE`, p.Reference).Scan(&saved.Reference, &saved.LimitMicros, &saved.InitialMicros, &saved.MaxCalls, &saved.InitialCalls, &saved.AccountSlots, &saved.Provider, &saved.AccountRef, &saved.Region, &saved.ProfileDigest)
	if e != nil {
		return saved, ai.ExecutionBudgetUsage{}, e
	}
	var cap int64
	e = s.tx.QueryRowContext(ctx, `SELECT COALESCE(max(max_calls),$2) FROM ai_execution_budget_amendments WHERE budget_reference=$1`, p.Reference, saved.MaxCalls).Scan(&cap)
	if e != nil {
		return saved, ai.ExecutionBudgetUsage{}, e
	}
	saved.MaxCalls = cap
	var used ai.ExecutionBudgetUsage
	e = s.tx.QueryRowContext(ctx, `SELECT $2+COALESCE(sum(micros),0),$3+count(*) FROM ai_execution_reservations WHERE budget_reference=$1`, p.Reference, saved.InitialMicros, saved.InitialCalls).Scan(&used.Micros, &used.Calls)
	return saved, used, e
}
func (s *Store) FindExecutionReservation(ctx context.Context, wid, id string) (ai.ExecutionReservation, bool, error) {
	var r ai.ExecutionReservation
	e := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,attempt_id::text,budget_reference,micros FROM ai_execution_reservations WHERE workspace_id=$1 AND attempt_id=$2`, wid, id).Scan(&r.WorkspaceID, &r.AttemptID, &r.Reference, &r.Micros)
	if errors.Is(e, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, e == nil, e
}
func (s *Store) AccountExecutionOccupancy(ctx context.Context, provider, account, region string) (int, bool, error) {
	_, e := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ai-account:"+provider+":"+account+":"+region)
	if e != nil {
		return 0, false, e
	}
	var count int
	var unknown bool
	e = s.tx.QueryRowContext(ctx, `SELECT count(*),COALESCE(bool_or(state='unknown' OR (state='submitting' AND prepared_at<clock_timestamp()-interval '5 minutes')),false) FROM ai_execution_active_attempts($1,$2,$3)`, provider, account, region).Scan(&count, &unknown)
	return count, unknown, e
}
func (s *Store) InsertExecutionReservation(ctx context.Context, r ai.ExecutionReservation) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO ai_execution_reservations(workspace_id,attempt_id,budget_reference,micros) VALUES($1,$2,$3,$4)`, r.WorkspaceID, r.AttemptID, r.Reference, r.Micros)
	return identityError(e)
}

var _ ai.ExecutionBudgetStore = (*Store)(nil)

func (s *Store) FindBudgetAmendment(ctx context.Context, id string) (ai.ExecutionBudgetAmendment, bool, error) {
	var a ai.ExecutionBudgetAmendment
	e := s.tx.QueryRowContext(ctx, `SELECT id::text,budget_reference,evidence_digest,reason,expected_calls,max_calls FROM ai_execution_budget_amendments WHERE id=$1`, id).Scan(&a.ID, &a.Reference, &a.EvidenceDigest, &a.Reason, &a.ExpectedCalls, &a.MaxCalls)
	if errors.Is(e, sql.ErrNoRows) {
		return a, false, nil
	}
	return a, e == nil, e
}
func (s *Store) InsertBudgetAmendment(ctx context.Context, a ai.ExecutionBudgetAmendment) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO ai_execution_budget_amendments(id,budget_reference,evidence_digest,reason,expected_calls,max_calls) VALUES($1,$2,$3,$4,$5,$6)`, a.ID, a.Reference, a.EvidenceDigest, a.Reason, a.ExpectedCalls, a.MaxCalls)
	return e
}
