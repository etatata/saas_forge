package mediastore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
)

const inspectionColumns = `id::text,workspace_id::text,action_id::text,admin_actor_id::text,digest,
 work_version_id::text,result_id::text,file_id::text,file_version_id::text,file_sha256,spec_digest,profile_digest,policy_ref,duration_ms,
 start_ms,end_ms,product,captions,sync,composition,sound,style,recorded_at`

func scanInspection(row interface{ Scan(...any) error }) (media.InspectionEvidence, bool, error) {
	var report media.InspectionEvidence
	source, checks := &report.Source, &report.Checks
	err := row.Scan(&report.ID, &report.WorkspaceID, &report.ActionID, &report.AdminID, &report.Digest,
		&source.WorkVersionID, &source.ResultID, &source.FileID, &source.FileVersionID, &source.FileSHA256,
		&source.SpecDigest, &source.ProfileDigest, &source.PolicyRef, &source.DurationMS,
		&report.StartMS, &report.EndMS, &checks.Product, &checks.Captions, &checks.Sync, &checks.Composition, &checks.Sound, &checks.Style, &report.RecordedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return media.InspectionEvidence{}, false, nil
	}
	report.RecordedAt = report.RecordedAt.UTC()
	return report, err == nil, err
}

func (s *Store) FindInspectionAction(ctx context.Context, wid, admin, action string) (media.InspectionEvidence, bool, error) {
	return scanInspection(s.tx.QueryRowContext(ctx, `SELECT `+inspectionColumns+` FROM work_version_inspections WHERE workspace_id=$1 AND admin_actor_id=$2 AND action_id=$3`, wid, admin, action))
}

func (s *Store) FindWorkInspection(ctx context.Context, wid, id string) (media.InspectionEvidence, bool, error) {
	return scanInspection(s.tx.QueryRowContext(ctx, `SELECT `+inspectionColumns+` FROM work_version_inspections WHERE workspace_id=$1 AND id=$2`, wid, id))
}

func (s *Store) RecentWorkInspections(ctx context.Context, wid string, source media.InspectionSource) ([]media.InspectionEvidence, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT `+inspectionColumns+` FROM work_version_inspections
 WHERE workspace_id=$1 AND work_version_id=$2 AND result_id=$3 AND file_id=$4 AND file_version_id=$5 AND file_sha256=$6
 AND spec_digest=$7 AND profile_digest=$8 AND policy_ref=$9 AND duration_ms=$10
 ORDER BY recorded_at DESC,id DESC LIMIT 20`, wid, source.WorkVersionID, source.ResultID, source.FileID, source.FileVersionID,
		source.FileSHA256, source.SpecDigest, source.ProfileDigest, source.PolicyRef, source.DurationMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var reports []media.InspectionEvidence
	for rows.Next() {
		report, _, err := scanInspection(rows)
		if err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	return reports, rows.Err()
}

func (s *Store) WorkInspectionForAssessment(ctx context.Context, wid, eventID string) (string, error) {
	var id string
	err := s.tx.QueryRowContext(ctx, `SELECT inspection_id::text FROM work_version_inspection_assessments
 WHERE workspace_id=$1 AND assessment_id=$2`, wid, eventID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s *Store) InsertWorkInspection(ctx context.Context, report media.InspectionEvidence) error {
	source, checks := report.Source, report.Checks
	_, err := s.tx.ExecContext(ctx, `INSERT INTO work_version_inspections(id,workspace_id,action_id,admin_actor_id,digest,
 work_version_id,result_id,file_id,file_version_id,file_sha256,spec_digest,profile_digest,policy_ref,duration_ms,
 start_ms,end_ms,product,captions,sync,composition,sound,style,recorded_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)`,
		report.ID, report.WorkspaceID, report.ActionID, report.AdminID, report.Digest,
		source.WorkVersionID, source.ResultID, source.FileID, source.FileVersionID, source.FileSHA256, source.SpecDigest,
		source.ProfileDigest, source.PolicyRef, source.DurationMS, report.StartMS, report.EndMS,
		checks.Product, checks.Captions, checks.Sync, checks.Composition, checks.Sound, checks.Style, report.RecordedAt)
	return assessmentWriteError(err)
}

func (s *Store) LinkWorkInspectionAssessment(ctx context.Context, wid, eventID, inspectionID string) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO work_version_inspection_assessments(workspace_id,assessment_id,inspection_id)
 VALUES($1,$2,$3) ON CONFLICT(assessment_id) DO NOTHING`, wid, eventID, inspectionID)
	if err != nil {
		return err
	}
	var matches bool
	err = s.tx.QueryRowContext(ctx, `SELECT inspection_id=$3 FROM work_version_inspection_assessments WHERE workspace_id=$1 AND assessment_id=$2`, wid, eventID, inspectionID).Scan(&matches)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !matches {
		return kernel.ErrConflict
	}
	return err
}

var _ media.InspectionStore = (*Store)(nil)
