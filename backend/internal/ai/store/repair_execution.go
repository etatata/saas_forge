package aistore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"saasforge.local/backend/internal/ai"
)

func (s *Store) FindRepairExecutionAuthority(ctx context.Context, wid, id string) (ai.RepairExecutionAuthority, bool, error) {
	var a ai.RepairExecutionAuthority
	var raw []byte
	e := s.tx.QueryRowContext(ctx, `SELECT document FROM ai_repair_execution_authorities WHERE workspace_id=$1 AND repair_id=$2`, wid, id).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return a, false, nil
	}
	if e != nil {
		return a, false, e
	}
	e = json.Unmarshal(raw, &a)
	return a, e == nil, e
}
func (s *Store) InsertRepairExecutionAuthority(ctx context.Context, a ai.RepairExecutionAuthority) error {
	raw, e := json.Marshal(a)
	if e != nil {
		return e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO ai_repair_execution_authorities(workspace_id,repair_id,video_task_id,request_id,run_id,unit_id,budget_reference,profile_digest,source_digest,compiler_rule,expected_calls,expected_micros,document) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, a.WorkspaceID, a.ID, a.TaskID, a.RequestID, a.RunID, a.UnitID, a.Reference, a.ProfileDigest, a.SourceDigest, a.CompilerRule, a.ExpectedCalls, a.ExpectedMicros, raw)
	return e
}
func (s *Store) FindRepairExecutionConsumption(ctx context.Context, wid, id string) (ai.RepairExecutionConsumption, bool, error) {
	var c ai.RepairExecutionConsumption
	e := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,repair_id::text,attempt_id::text,capability_code FROM ai_repair_execution_consumptions WHERE workspace_id=$1 AND attempt_id=$2`, wid, id).Scan(&c.WorkspaceID, &c.AuthorityID, &c.AttemptID, &c.CapabilityCode)
	if errors.Is(e, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, e == nil, e
}
func (s *Store) RepairExecutionStageUsed(ctx context.Context, wid, id, capability string) (bool, error) {
	var used bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_repair_execution_consumptions WHERE workspace_id=$1 AND repair_id=$2 AND capability_code=$3)`, wid, id, capability).Scan(&used)
	return used, e
}
func (s *Store) InsertRepairExecutionConsumption(ctx context.Context, c ai.RepairExecutionConsumption) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO ai_repair_execution_consumptions(workspace_id,repair_id,attempt_id,capability_code) VALUES($1,$2,$3,$4)`, c.WorkspaceID, c.AuthorityID, c.AttemptID, c.CapabilityCode)
	return e
}

var _ ai.RepairExecutionStore = (*Store)(nil)
