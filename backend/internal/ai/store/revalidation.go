package aistore

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/ai"
	"saasforge.local/backend/internal/kernel"
	"errors"
)

func (s *Store) FindValidationArtifact(ctx context.Context, wid, id string) (ai.ValidationArtifact, bool, error) {
	var a ai.ValidationArtifact
	a.WorkspaceID = wid
	a.AttemptID = id
	e := s.tx.QueryRowContext(ctx, `SELECT source_output_id::text,sha256,byte_size,kind FROM ai_revalidation_artifacts WHERE workspace_id=$1 AND attempt_id=$2`, wid, id).Scan(&a.SourceOutputID, &a.SHA256, &a.ByteSize, &a.Kind)
	if errors.Is(e, sql.ErrNoRows) {
		return a, false, nil
	}
	return a, e == nil, e
}
func (s *Store) InsertValidationArtifact(ctx context.Context, a ai.ValidationArtifact) error {
	old, found, e := s.FindValidationArtifact(ctx, a.WorkspaceID, a.AttemptID)
	if e != nil {
		return e
	}
	if found {
		if old != a {
			return kernel.ErrConflict
		}
		return nil
	}

	_, e = s.tx.ExecContext(ctx, `INSERT INTO ai_revalidation_artifacts(workspace_id,attempt_id,source_output_id,sha256,byte_size,kind) VALUES($1,$2,$3,$4,$5,$6)`, a.WorkspaceID, a.AttemptID, a.SourceOutputID, a.SHA256, a.ByteSize, a.Kind)
	return e
}
func (s *Store) RecordValidationReview(ctx context.Context, wid, id, sha, evidence, result string) error {
	a, found, e := s.FindValidationArtifact(ctx, wid, id)
	if e != nil {
		return e
	}
	if !found || a.Kind != "image" || a.SHA256 != sha || len(evidence) != 64 {
		return kernel.ErrConflict
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO ai_revalidation_reviews(workspace_id,attempt_id,sha256,evidence_digest,rule_version,result) VALUES($1,$2,$3,$4,'product-facts-revalidation-v2',$5) ON CONFLICT DO NOTHING`, wid, id, sha, evidence, result)
	if e != nil {
		return e
	}
	var actualSHA, actualEvidence, actualResult string
	e = s.tx.QueryRowContext(ctx, `SELECT sha256,evidence_digest,result FROM ai_revalidation_reviews WHERE workspace_id=$1 AND attempt_id=$2`, wid, id).Scan(&actualSHA, &actualEvidence, &actualResult)
	if e != nil {
		return e
	}
	if actualSHA != sha || actualEvidence != evidence || actualResult != result {
		return kernel.ErrConflict
	}
	return nil
}
func (s *Store) RequireValidationReview(ctx context.Context, a ai.ValidationArtifact) error {
	var ok bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_revalidation_reviews WHERE workspace_id=$1 AND attempt_id=$2 AND sha256=$3 AND result='passed' AND rule_version='product-facts-revalidation-v2')`, a.WorkspaceID, a.AttemptID, a.SHA256).Scan(&ok)
	if e != nil {
		return e
	}
	if !ok {
		return kernel.ErrConflict
	}
	return nil
}

func (s *Store) RequireValidationBudget(ctx context.Context, p ai.ExecutionBudgetPolicy) error {
	saved, _, e := s.LockExecutionBudget(ctx, p)
	if e != nil {
		return e
	}
	if saved != p {
		return kernel.ErrConflict
	}
	var ok bool
	e = s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_execution_budget_amendments WHERE budget_reference=$1 AND expected_calls=7 AND max_calls=9)`, p.Reference).Scan(&ok)
	if e != nil {
		return e
	}
	if !ok || p.MaxCalls != 9 {
		return kernel.ErrConflict
	}
	return nil
}
