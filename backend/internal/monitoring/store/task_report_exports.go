package monitoringstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring"
)

func (s *TaskReports) SaveTaskReportExport(ctx context.Context, request monitoring.TaskReportExport) (monitoring.TaskReportExport, error) {
	export := request
	err := s.tx.QueryRowContext(ctx, `SELECT id::text FROM monitoring_task_report_exports
		WHERE owner_id=$1 AND report_id=$2 AND fields=$3 AND purpose=$4`,
		s.ownerID, request.ReportID, request.Fields, request.Purpose).Scan(&export.ID)
	if !errors.Is(err, sql.ErrNoRows) {
		return export, err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO monitoring_task_report_exports(id,owner_id,report_id,fields,purpose)
		VALUES($1,$2,$3,$4,$5)`,
		request.ID, s.ownerID, request.ReportID, request.Fields, request.Purpose)
	export.ID = request.ID
	var state interface{ SQLState() string }
	if errors.As(err, &state) && state.SQLState() == "23505" {
		return monitoring.TaskReportExport{}, monitoring.ErrReportActionRace
	}
	return export, err
}

func (s *TaskReports) FindTaskReportExport(ctx context.Context, reportID, exportID string) (monitoring.TaskReportExport, error) {
	export := monitoring.TaskReportExport{ID: exportID, ReportID: reportID}
	err := s.tx.QueryRowContext(ctx, `SELECT fields,purpose FROM monitoring_task_report_exports WHERE owner_id=$1 AND report_id=$2 AND id=$3`,
		s.ownerID, reportID, exportID).Scan(&export.Fields, &export.Purpose)
	if errors.Is(err, sql.ErrNoRows) {
		return monitoring.TaskReportExport{}, kernel.ErrNotFound
	}
	return export, err
}
