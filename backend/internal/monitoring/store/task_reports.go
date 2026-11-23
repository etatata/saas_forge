package monitoringstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring"
)

type TaskReports struct {
	tx      *sql.Tx
	ownerID string
}

func NewTaskReports(tx *sql.Tx, ownerID string) *TaskReports {
	return &TaskReports{tx: tx, ownerID: ownerID}
}

func (s *TaskReports) SourceReadAt(ctx context.Context) (time.Time, error) {
	var at time.Time
	err := s.tx.QueryRowContext(ctx, `SELECT transaction_timestamp()`).Scan(&at)
	return at.UTC(), err
}

func (s *TaskReports) FindTaskReportAction(ctx context.Context, actionKey string) (monitoring.TaskReport, string, error) {
	var report monitoring.TaskReport
	var digest string
	var header []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document,request_digest FROM monitoring_task_reports WHERE owner_id=$1 AND action_key=$2`, s.ownerID, actionKey).Scan(&header, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return report, "", nil
	}
	if err != nil {
		return report, "", err
	}
	err = json.Unmarshal(header, &report)
	return report, digest, err
}

func (s *TaskReports) InsertTaskReport(ctx context.Context, report monitoring.TaskReport, items []monitoring.TaskReportItem, actionKey, requestDigest string) error {
	header, err := json.Marshal(report)
	if err != nil {
		return err
	}
	rows, err := json.Marshal(items)
	if err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO monitoring_task_reports(id,owner_id,document,items,action_key,request_digest) VALUES($1,$2,$3,$4,$5,$6)`,
		report.ID, s.ownerID, header, rows, actionKey, requestDigest)
	var state interface{ SQLState() string }
	if errors.As(err, &state) && state.SQLState() == "23505" {
		// Another request may have committed this key after our snapshot.
		// A later retry can read the already committed receipt.
		return monitoring.ErrReportActionRace
	}
	return err
}

func (s *TaskReports) ReadTaskReport(ctx context.Context, id string, offset, limit int) (monitoring.TaskReport, []monitoring.TaskReportItem, error) {
	var report monitoring.TaskReport
	var items []monitoring.TaskReportItem
	var header, rows []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document,
 (SELECT COALESCE(jsonb_agg(p.value ORDER BY p.ordinality),'[]'::jsonb) FROM (
  SELECT value,ordinality FROM jsonb_array_elements(items) WITH ORDINALITY
  ORDER BY ordinality LIMIT $4 OFFSET $3
 ) p) FROM monitoring_task_reports WHERE id=$1 AND owner_id=$2`, id, s.ownerID, offset, limit).Scan(&header, &rows)
	if errors.Is(err, sql.ErrNoRows) {
		return report, nil, kernel.ErrNotFound
	}
	if err != nil {
		return report, nil, err
	}
	if err := json.Unmarshal(header, &report); err != nil {
		return report, nil, err
	}
	err = json.Unmarshal(rows, &items)
	return report, items, err
}
