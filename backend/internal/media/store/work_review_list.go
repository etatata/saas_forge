package mediastore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/kernel"
)

type ReviewWorkPosition struct {
	WorkID, ProjectID, RequestID, TaskID, TaskKind, VariantKey, DefaultVersionID string
	LatestVersionID, SampleVersionID                                             string
}

func (s *Store) ListReviewWorks(ctx context.Context, wid, after string, limit int) ([]ReviewWorkPosition, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT w.id::text,w.project_id::text,w.request_id::text,w.video_task_id::text,w.task_kind,w.variant_key,
 COALESCE(selected.id::text,''),COALESCE(NULLIF(latest.id,selected.id)::text,''),COALESCE(sample.id::text,'')
 FROM works w
 LEFT JOIN LATERAL (
  SELECT v.id FROM work_versions v
  JOIN work_version_outputs o ON o.workspace_id=v.workspace_id AND o.work_version_id=v.id
  WHERE v.workspace_id=w.workspace_id AND v.work_id=w.id AND COALESCE(v.production_range->>'purpose','final')='final'
  ORDER BY EXISTS(
   SELECT 1 FROM work_version_axis_heads h JOIN work_version_assessment_events e
    ON e.workspace_id=h.workspace_id AND e.id=h.event_id
   WHERE h.workspace_id=v.workspace_id AND h.work_version_id=v.id AND h.stream='acceptance' AND e.state='accepted'
  ) DESC,v.ordinal DESC
  LIMIT 1
 ) selected ON true
 LEFT JOIN LATERAL (
  SELECT v.id FROM work_versions v
  WHERE v.workspace_id=w.workspace_id AND v.work_id=w.id AND COALESCE(v.production_range->>'purpose','final')='final'
  ORDER BY v.ordinal DESC LIMIT 1
 ) latest ON true
 LEFT JOIN LATERAL (
  SELECT v.id FROM work_versions v
  JOIN work_version_outputs o ON o.workspace_id=v.workspace_id AND o.work_version_id=v.id
  WHERE v.workspace_id=w.workspace_id AND v.work_id=w.id AND v.production_range->>'purpose'='sample'
  ORDER BY v.ordinal DESC LIMIT 1
 ) sample ON true
 WHERE w.workspace_id=$1 AND w.task_kind IN ('single','variant')
 AND ($2='' OR (w.created_at,w.id)<(SELECT a.created_at,a.id FROM works a WHERE a.workspace_id=$1 AND a.id=NULLIF($2,'')::uuid AND a.task_kind IN ('single','variant')))
 ORDER BY w.created_at DESC,w.id DESC LIMIT $3`, wid, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReviewWorkPosition{}
	for rows.Next() {
		var item ReviewWorkPosition
		if err := rows.Scan(&item.WorkID, &item.ProjectID, &item.RequestID, &item.TaskID, &item.TaskKind, &item.VariantKey, &item.DefaultVersionID, &item.LatestVersionID, &item.SampleVersionID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ReadSingleWorkHistory returns the project and task containing the exact history.
func (s *Store) ReadSingleWorkHistory(ctx context.Context, wid, work string) (ReviewWorkPosition, error) {
	out := ReviewWorkPosition{WorkID: work}
	err := s.tx.QueryRowContext(ctx, `SELECT project_id::text,video_task_id::text
 FROM works WHERE workspace_id=$1 AND id=$2 AND task_kind='single'`, wid, work).Scan(&out.ProjectID, &out.TaskID)
	if errors.Is(err, sql.ErrNoRows) {
		return ReviewWorkPosition{}, kernel.ErrNotFound
	}
	return out, err
}

func (s *Store) ListFinalWorkVersionIDs(ctx context.Context, wid, work string, before int64, limit int) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT v.id::text FROM work_versions v
 WHERE v.workspace_id=$1 AND v.work_id=$2 AND ($3=0 OR v.ordinal<$3)
 AND COALESCE(v.production_range->>'purpose','final')='final'
 ORDER BY v.ordinal DESC LIMIT $4`, wid, work, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
