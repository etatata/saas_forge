package opsstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
)

func (s *Store) DBNow(ctx context.Context) (time.Time, error) {
	var at time.Time
	e := s.tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&at)
	return at.UTC(), e
}
func (s *Store) LockPlatformRepairBusiness(ctx context.Context, wid, business string) error {
	key, _ := json.Marshal([]string{"platform-repair", wid, business})
	_, e := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, string(key))
	return e
}
func (s *Store) FindPlatformRepair(ctx context.Context, wid, business string) (ops.PlatformRepairReceipt, bool, error) {
	var out ops.PlatformRepairReceipt
	var raw []byte
	e := s.tx.QueryRowContext(ctx, `SELECT c.document FROM ops_platform_repair_requests r JOIN ops_platform_repair_receipts c ON c.request_id=r.id AND c.workspace_id=r.workspace_id WHERE r.workspace_id=$1 AND r.business_ref=$2`, wid, business).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return out, false, nil
	}
	if e != nil {
		return out, false, e
	}
	if json.Unmarshal(raw, &out) != nil {
		return out, false, kernel.ErrConflict
	}
	return out, true, nil
}
func (s *Store) FindPlatformRepairRequest(ctx context.Context, wid, id string) (ops.PlatformRepairRequest, error) {
	var out ops.PlatformRepairRequest
	var raw []byte
	e := s.tx.QueryRowContext(ctx, `SELECT document FROM ops_platform_repair_requests WHERE workspace_id=$1 AND id=$2`, wid, id).Scan(&raw)
	if e != nil {
		return out, e
	}
	e = json.Unmarshal(raw, &out)
	return out, e
}
func (s *Store) InsertPlatformRepairRequest(ctx context.Context, r ops.PlatformRepairRequest) error {
	raw, e := json.Marshal(r)
	if e != nil {
		return e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO ops_platform_repair_requests(id,workspace_id,business_ref,actor_id,source_work_version_id,quality_event_id,source_task_id,source_request_id,project_id,source_creator_id,source_file_id,source_file_version_id,source_sha256,document_digest,scope_digest,quality_policy,policy,created_at,document) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`, r.ID, r.Input.WorkspaceID, r.Input.BusinessRef, r.ActorID, r.Input.SourceWorkVersionID, r.Input.QualityEventID, r.Source.TaskID, r.Source.RequestID, r.Source.ProjectID, r.Source.CreatorID, r.Source.FileID, r.Source.FileVersionID, r.Source.FileSHA256, r.Source.DocumentDigest, r.Source.ScopeDigest, r.Source.QualityPolicy, r.Policy, r.CreatedAt, raw)
	return e
}
func (s *Store) InsertPlatformRepairReceipt(ctx context.Context, r ops.PlatformRepairReceipt) error {
	raw, e := json.Marshal(r)
	if e != nil {
		return e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO ops_platform_repair_receipts(id,workspace_id,request_id,child_task_id,child_request_id,input_digest,recorded_at,document) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, r.ID, r.Request.Input.WorkspaceID, r.Request.ID, r.Effect.TaskID, r.Effect.RequestID, r.Effect.InputDigest, r.RecordedAt, raw)
	return e
}

var _ ops.PlatformRepairStore = (*Store)(nil)
