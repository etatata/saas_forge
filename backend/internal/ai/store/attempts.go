// Package aistore binds ai identity ports to an existing transaction.
package aistore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"
	"saasforge.local/backend/internal/ai"
	"saasforge.local/backend/internal/kernel"
)

type Store struct{ tx *sql.Tx }

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }

func (s *Store) LockAttemptSlot(ctx context.Context, wid, job string, n int64) error {
	_, err := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "ai-attempt:"+wid+":"+job+":"+strconv.FormatInt(n, 10))
	return err
}

const attemptColumns = `id::text,workspace_id::text,run_id::text,job_id::text,billing_unit_id::text,attempt_number,provider_request_key::text,capability_id::text,capability_version_id::text,capability_code,tier_id::text,tier_version_id::text,assignment_id::text,assignment_version_id::text,route_id::text,route_version_id::text,provider,model,account_ref,region,trace_id,span_id,input_digest,prepared_at,compilation_rule,compilation_digest,COALESCE(execution_verification_id::text,''),execution_constraints_digest,reference_rule,reference_scope_digest,reference_digest,COALESCE(reference_bindings::text,''),execution_source_digest`

func scanAttempt(row *sql.Row) (ai.Attempt, bool, error) {
	var a ai.Attempt
	x := &a.Selection
	m := &a.Metadata
	err := row.Scan(&a.ID, &a.WorkspaceID, &a.RunID, &a.JobID, &a.UnitID, &a.Number, &a.ProviderRequestKey, &x.CapabilityID, &x.CapabilityVersionID, &x.CapabilityCode, &x.TierID, &x.TierVersionID, &x.AssignmentID, &x.AssignmentVersionID, &x.RouteID, &x.RouteVersionID, &x.Provider, &x.Model, &x.AccountRef, &x.Region, &m.TraceID, &m.SpanID, &m.InputDigest, &a.PreparedAt, &m.CompilationRule, &m.CompilationDigest, &m.ExecutionVerificationID, &m.ExecutionConstraintsDigest, &m.ReferenceRule, &m.ReferenceScopeDigest, &m.ReferenceDigest, &m.ReferenceBindings, &m.ExecutionSourceDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	if err == nil && m.ReferenceBindings != "" {
		items, e := ai.ParseReferenceBindings(m.ReferenceBindings)
		if e != nil {
			return a, false, e
		}
		m.ReferenceBindings, err = ai.CanonicalReferenceBindings(items)
	}
	a.PreparedAt = a.PreparedAt.UTC()
	return a, err == nil, err
}
func (s *Store) FindAttempt(ctx context.Context, wid, job string, n int64) (ai.Attempt, bool, error) {
	return scanAttempt(s.tx.QueryRowContext(ctx, `SELECT `+attemptColumns+` FROM ai_attempts WHERE workspace_id=$1 AND job_id=$2 AND attempt_number=$3`, wid, job, n))
}
func (s *Store) LockAttempt(ctx context.Context, wid, id string) (ai.Attempt, bool, error) {
	return scanAttempt(s.tx.QueryRowContext(ctx, `SELECT `+attemptColumns+` FROM ai_attempts WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, id))
}
func (s *Store) InsertAttempt(ctx context.Context, a ai.Attempt) error {
	x, m := a.Selection, a.Metadata
	_, err := s.tx.ExecContext(ctx, `INSERT INTO ai_attempts(id,workspace_id,run_id,job_id,billing_unit_id,attempt_number,provider_request_key,capability_id,capability_version_id,capability_code,tier_id,tier_version_id,assignment_id,assignment_version_id,route_id,route_version_id,provider,model,account_ref,region,trace_id,span_id,input_digest,prepared_at,compilation_rule,compilation_digest,execution_verification_id,execution_constraints_digest,reference_rule,reference_scope_digest,reference_digest,reference_bindings,execution_source_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,NULLIF($27,'')::uuid,$28,$29,$30,$31,NULLIF($32,'')::jsonb,$33)`, a.ID, a.WorkspaceID, a.RunID, a.JobID, a.UnitID, a.Number, a.ProviderRequestKey, x.CapabilityID, x.CapabilityVersionID, x.CapabilityCode, x.TierID, x.TierVersionID, x.AssignmentID, x.AssignmentVersionID, x.RouteID, x.RouteVersionID, x.Provider, x.Model, x.AccountRef, x.Region, m.TraceID, m.SpanID, m.InputDigest, a.PreparedAt, m.CompilationRule, m.CompilationDigest, m.ExecutionVerificationID, m.ExecutionConstraintsDigest, m.ReferenceRule, m.ReferenceScopeDigest, m.ReferenceDigest, m.ReferenceBindings, m.ExecutionSourceDigest)
	return identityError(err)
}
func (s *Store) FindExternal(ctx context.Context, wid, id string) (ai.ExternalIdentity, bool, error) {
	var x ai.ExternalIdentity
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,attempt_id::text,provider,account_ref,region,external_id,observed_at FROM ai_attempt_external_ids WHERE workspace_id=$1 AND attempt_id=$2`, wid, id).Scan(&x.WorkspaceID, &x.AttemptID, &x.Provider, &x.AccountRef, &x.Region, &x.ExternalID, &x.ObservedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return x, false, nil
	}
	x.ObservedAt = x.ObservedAt.UTC()
	return x, err == nil, err
}
func (s *Store) InsertExternal(ctx context.Context, x ai.ExternalIdentity) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO ai_attempt_external_ids(workspace_id,attempt_id,provider,account_ref,region,external_id,observed_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, x.WorkspaceID, x.AttemptID, x.Provider, x.AccountRef, x.Region, x.ExternalID, x.ObservedAt)
	return identityError(err)
}
func identityError(err error) error {
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) && pgerr.Code == "23505" {
		return fmt.Errorf("%w: %w", kernel.ErrConflict, err)
	}
	return err
}

var _ ai.AttemptStore = (*Store)(nil)
