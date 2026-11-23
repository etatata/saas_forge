package billingstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	"errors"
)

func (s *Store) InsertPlatformRepairStage(ctx context.Context, r billing.PlatformRepairStageAuthorization) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO billing_platform_repair_stages(id,workspace_id,request_id,source_task_id,source_output_id,original_action_id,capability_code,unit_id,line_key,logical_unit_id,repair_scope_id,quantity,source_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, r.ID, r.WorkspaceID, r.RequestID, r.SourceTaskID, r.SourceOutputID, r.OriginalActionID, r.CapabilityCode, r.UnitID, r.LineKey, r.LogicalUnitID, r.RepairScopeID, r.Quantity, r.SourceDigest)
	return e
}

func (s *Store) ReadPlatformRepairStage(ctx context.Context, wid, request, capability string) (billing.PlatformRepairStageAuthorization, bool, error) {
	var r billing.PlatformRepairStageAuthorization
	e := s.tx.QueryRowContext(ctx, `SELECT id::text,workspace_id::text,request_id::text,source_task_id::text,source_output_id::text,original_action_id::text,capability_code,unit_id::text,line_key,logical_unit_id::text,repair_scope_id::text,quantity,source_digest FROM billing_platform_repair_stages WHERE workspace_id=$1 AND request_id=$2 AND capability_code=$3`, wid, request, capability).Scan(&r.ID, &r.WorkspaceID, &r.RequestID, &r.SourceTaskID, &r.SourceOutputID, &r.OriginalActionID, &r.CapabilityCode, &r.UnitID, &r.LineKey, &r.LogicalUnitID, &r.RepairScopeID, &r.Quantity, &r.SourceDigest)
	if errors.Is(e, sql.ErrNoRows) {
		return r, false, nil
	}
	return r, e == nil, e
}
