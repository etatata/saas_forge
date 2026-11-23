package billingstore

import (
	"context"
	"dianying.local/backend/internal/billing"
)

func (s *Store) InsertControlFrontierClosure(ctx context.Context, f billing.ControlFrontierClosure) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO billing_control_frontier_closures(id,workspace_id,unit_id,line_key,capability_code,source_event_id,video_task_id,scope_id,cycle) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, f.ID, f.WorkspaceID, f.UnitID, f.LineKey, f.CapabilityCode, f.SourceEventID, f.TaskID, f.ScopeID, f.Cycle)
	return e
}
func (s *Store) GenerationLineClosed(ctx context.Context, wid, unit, line string) (bool, error) {
	var closed bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_settlement_actions WHERE workspace_id=$1 AND unit_id=$2 AND line_key=$3 AND kind='close')`, wid, unit, line).Scan(&closed)
	return closed, e
}
