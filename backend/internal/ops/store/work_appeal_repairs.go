package opsstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/ops"
)

const workAppealRepairSelect = `SELECT a.id::text,a.workspace_id::text,a.work_version_id::text,a.appeal_id::text,a.quality_event_id::text,
 a.file_id::text,a.file_version_id::text,a.file_sha256,a.actor_id::text,a.action_id::text,a.security_version,a.authorized_until,
 COALESCE(r.outcome,'registered'),COALESCE(r.repair_id::text,'')
 FROM ops_work_appeal_repair_authorizations a LEFT JOIN ops_work_appeal_repair_receipts r
 ON r.workspace_id=a.workspace_id AND r.authorization_id=a.id WHERE a.workspace_id=$1 AND `

func scanWorkAppealRepair(row *sql.Row) (ops.WorkAppealRepairDisposition, bool, error) {
	var v ops.WorkAppealRepairDisposition
	err := row.Scan(&v.ID, &v.WorkspaceID, &v.WorkVersionID, &v.AppealID, &v.QualityEventID, &v.FileID, &v.FileVersionID,
		&v.FileSHA256, &v.ActorID, &v.ActionID, &v.SecurityVersion, &v.AuthorizedUntil, &v.Outcome, &v.RepairID)
	if errors.Is(err, sql.ErrNoRows) {
		return v, false, nil
	}
	v.AuthorizedUntil = v.AuthorizedUntil.UTC()
	return v, err == nil, err
}

func (s *Store) FindWorkAppealRepair(ctx context.Context, wid, id string) (ops.WorkAppealRepairDisposition, bool, error) {
	return scanWorkAppealRepair(s.tx.QueryRowContext(ctx, workAppealRepairSelect+`a.id=$2`, wid, id))
}

func (s *Store) FindWorkAppealRepairAction(ctx context.Context, wid, actor, action string) (ops.WorkAppealRepairDisposition, bool, error) {
	return scanWorkAppealRepair(s.tx.QueryRowContext(ctx, workAppealRepairSelect+`a.actor_id=$2 AND a.action_id=$3`, wid, actor, action))
}

func (s *Store) HasActiveWorkAppealRepair(ctx context.Context, wid, version, qualityEvent string) (bool, error) {
	var found bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM ops_work_appeal_repair_authorizations a LEFT JOIN ops_work_appeal_repair_receipts r
 ON r.workspace_id=a.workspace_id AND r.authorization_id=a.id
 WHERE a.workspace_id=$1 AND a.work_version_id=$2 AND a.quality_event_id=$3
 AND (r.outcome IS NULL OR r.outcome='prepared'))`, wid, version, qualityEvent).Scan(&found)
	return found, err
}

func (s *Store) LockWorkAppealRepair(ctx context.Context, wid, id string) error {
	_, err := s.tx.ExecContext(ctx, `SELECT id FROM ops_work_appeal_repair_authorizations WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, id)
	return err
}

func (s *Store) InsertWorkAppealRepair(ctx context.Context, v ops.WorkAppealRepairAuthorization) (bool, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO ops_work_appeal_repair_authorizations
 (id,workspace_id,appeal_id,quality_event_id,work_version_id,file_id,file_version_id,file_sha256,actor_id,security_version,action_id,authorized_until)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT(workspace_id,actor_id,action_id) DO NOTHING`,
		v.ID, v.WorkspaceID, v.AppealID, v.QualityEventID, v.WorkVersionID, v.FileID, v.FileVersionID, v.FileSHA256,
		v.ActorID, v.SecurityVersion, v.ActionID, v.AuthorizedUntil)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows == 1, err
}

func (s *Store) InsertWorkAppealRepairReceipt(ctx context.Context, v ops.WorkAppealRepairDisposition) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO ops_work_appeal_repair_receipts
 (workspace_id,authorization_id,outcome,repair_id) VALUES($1,$2,$3,NULLIF($4,'')::uuid)`, v.WorkspaceID, v.ID, v.Outcome, v.RepairID)
	return err
}
