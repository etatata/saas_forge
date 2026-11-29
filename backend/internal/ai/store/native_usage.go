package aistore

import (
	"context"
	"database/sql"
	"errors"
	"saasforge.local/backend/internal/ai"
)

func (s *Store) FindNativeUsage(ctx context.Context, wid, id string) (ai.UsageObservation, bool, error) {
	var out ai.UsageObservation
	e := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,attempt_id::text,capability_code,input_tokens,output_tokens,image_count,observed_at FROM ai_native_usage WHERE workspace_id=$1 AND attempt_id=$2`, wid, id).Scan(&out.WorkspaceID, &out.AttemptID, &out.Capability, &out.InputTokens, &out.OutputTokens, &out.ImageCount, &out.ObservedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return out, false, nil
	}
	out.ObservedAt = out.ObservedAt.UTC()
	return out, e == nil, e
}
func (s *Store) InsertNativeUsage(ctx context.Context, in ai.UsageObservation) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO ai_native_usage(workspace_id,attempt_id,capability_code,input_tokens,output_tokens,image_count,observed_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, in.WorkspaceID, in.AttemptID, in.Capability, in.InputTokens, in.OutputTokens, in.ImageCount, in.ObservedAt)
	return identityError(e)
}

var _ ai.NativeUsageStore = (*Store)(nil)
