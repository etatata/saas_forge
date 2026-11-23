package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/kernel"
	"errors"
)

// Frozen pre-0092 fixture adapter for tests which deliberately build an older
// schema before migration. Production stores always require the latest schema.
// It rejects new compilation metadata rather than silently dropping it.
type historicalAIStore struct {
	*aistore.Store
	tx *sql.Tx
}

func historicalAI(tx *sql.Tx) *historicalAIStore { return &historicalAIStore{aistore.New(tx), tx} }

const historicalAttemptColumns = `id::text,workspace_id::text,run_id::text,job_id::text,billing_unit_id::text,attempt_number,provider_request_key::text,capability_id::text,capability_version_id::text,capability_code,tier_id::text,tier_version_id::text,assignment_id::text,assignment_version_id::text,route_id::text,route_version_id::text,provider,model,account_ref,region,trace_id,span_id,input_digest,prepared_at`

func scanHistoricalAttempt(row *sql.Row) (ai.Attempt, bool, error) {
	var a ai.Attempt
	s := &a.Selection
	m := &a.Metadata
	e := row.Scan(&a.ID, &a.WorkspaceID, &a.RunID, &a.JobID, &a.UnitID, &a.Number, &a.ProviderRequestKey, &s.CapabilityID, &s.CapabilityVersionID, &s.CapabilityCode, &s.TierID, &s.TierVersionID, &s.AssignmentID, &s.AssignmentVersionID, &s.RouteID, &s.RouteVersionID, &s.Provider, &s.Model, &s.AccountRef, &s.Region, &m.TraceID, &m.SpanID, &m.InputDigest, &a.PreparedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return a, false, nil
	}
	a.PreparedAt = a.PreparedAt.UTC()
	return a, e == nil, e
}
func (s *historicalAIStore) FindAttempt(ctx context.Context, wid, job string, n int64) (ai.Attempt, bool, error) {
	return scanHistoricalAttempt(s.tx.QueryRowContext(ctx, `SELECT `+historicalAttemptColumns+` FROM ai_attempts WHERE workspace_id=$1 AND job_id=$2 AND attempt_number=$3`, wid, job, n))
}
func (s *historicalAIStore) LockAttempt(ctx context.Context, wid, id string) (ai.Attempt, bool, error) {
	return scanHistoricalAttempt(s.tx.QueryRowContext(ctx, `SELECT `+historicalAttemptColumns+` FROM ai_attempts WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, id))
}
func (s *historicalAIStore) InsertAttempt(ctx context.Context, a ai.Attempt) error {
	m := a.Metadata
	snap := a.Selection
	if m.CompilationRule != "" || m.CompilationDigest != "" || m.ExecutionVerificationID != "" || m.ExecutionConstraintsDigest != "" || m.ReferenceRule != "" || m.ReferenceScopeDigest != "" || m.ReferenceDigest != "" || m.ReferenceBindings != "" {
		return kernel.ErrInvalid
	}
	_, e := s.tx.ExecContext(ctx, `INSERT INTO ai_attempts(id,workspace_id,run_id,job_id,billing_unit_id,attempt_number,provider_request_key,capability_id,capability_version_id,capability_code,tier_id,tier_version_id,assignment_id,assignment_version_id,route_id,route_version_id,provider,model,account_ref,region,trace_id,span_id,input_digest,prepared_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24)`, a.ID, a.WorkspaceID, a.RunID, a.JobID, a.UnitID, a.Number, a.ProviderRequestKey, snap.CapabilityID, snap.CapabilityVersionID, snap.CapabilityCode, snap.TierID, snap.TierVersionID, snap.AssignmentID, snap.AssignmentVersionID, snap.RouteID, snap.RouteVersionID, snap.Provider, snap.Model, snap.AccountRef, snap.Region, m.TraceID, m.SpanID, m.InputDigest, a.PreparedAt)
	return e
}

const historicalEvidenceColumns = `id::text,workspace_id::text,attempt_id::text,event_id::text,sequence,direction,observed_at,schema_version,policy_version,payload_state,metadata_bytes,digest,model,duration,resolution,watermark,prompt_present,media_count,http_status,external_id,request_id,provider_state,transport_state`

func (s *historicalAIStore) FindEvidence(ctx context.Context, wid, attempt, event string) (ai.Evidence, bool, error) {
	var item ai.Evidence
	m := &item.Metadata
	err := s.tx.QueryRowContext(ctx, `SELECT `+historicalEvidenceColumns+` FROM ai_attempt_evidence WHERE workspace_id=$1 AND attempt_id=$2 AND event_id=$3`, wid, attempt, event).
		Scan(&item.ID, &item.WorkspaceID, &item.AttemptID, &item.EventID, &item.Sequence, &item.Direction, &item.ObservedAt,
			&item.SchemaVersion, &item.PolicyVersion, &item.PayloadState, &item.MetadataBytes, &item.Digest,
			&m.Model, &m.Duration, &m.Resolution, &m.Watermark, &m.PromptPresent, &m.MediaCount,
			&m.HTTPStatus, &m.ExternalID, &m.RequestID, &m.ProviderState, &m.TransportState)
	if errors.Is(err, sql.ErrNoRows) {
		return ai.Evidence{}, false, nil
	}
	item.ObservedAt = item.ObservedAt.UTC()
	return item, err == nil, err
}

func (s *historicalAIStore) InsertEvidence(ctx context.Context, item ai.Evidence) error {
	m := item.Metadata
	if !m.TransportTiming.IsZero() || m.TransportCallID != "" {
		return kernel.ErrInvalid
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO ai_attempt_evidence(id,workspace_id,attempt_id,event_id,sequence,direction,observed_at,schema_version,policy_version,payload_state,metadata_bytes,digest,model,duration,resolution,watermark,prompt_present,media_count,http_status,external_id,request_id,provider_state,transport_state)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)`,
		item.ID, item.WorkspaceID, item.AttemptID, item.EventID, item.Sequence, item.Direction, item.ObservedAt,
		item.SchemaVersion, item.PolicyVersion, item.PayloadState, item.MetadataBytes, item.Digest,
		m.Model, m.Duration, m.Resolution, m.Watermark, m.PromptPresent, m.MediaCount, m.HTTPStatus, m.ExternalID, m.RequestID, m.ProviderState, m.TransportState)
	return err
}

func prepareHistoricalAttempt(f admissionFixture, in ai.AttemptInput) (ai.Attempt, error) {
	var a ai.Attempt
	e := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		var e error
		a, e = ai.PrepareAttemptTx(context.Background(), historicalAI(tx), in, f.now())
		return e
	})
	return a, e
}
