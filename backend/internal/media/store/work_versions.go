package mediastore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
)

type Store struct{ tx *sql.Tx }

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }
func (s *Store) DBNow(ctx context.Context) (time.Time, error) {
	var at time.Time
	err := s.tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&at)
	return at.UTC(), err
}

const versionColumns = `v.id::text,v.work_id::text,v.compose_job_id::text,v.workspace_id::text,v.project_id::text,v.request_id::text,v.video_task_id::text,w.task_kind,w.variant_key,v.run_id::text,v.graph_id::text,v.node_key,v.input_digest,v.spec_digest,v.ordinal,v.created_at,to_jsonb(v)->'production_range',COALESCE(NULLIF(v.node_kind,'compose'),'')`
const versionFrom = ` FROM work_versions v JOIN works w ON w.workspace_id=v.workspace_id AND w.id=v.work_id`

func scanVersion(row *sql.Row) (media.WorkVersion, bool, error) {
	var v media.WorkVersion
	var production []byte
	err := row.Scan(&v.ID, &v.WorkID, &v.ComposeJobID, &v.WorkspaceID, &v.ProjectID, &v.RequestID, &v.TaskID, &v.TaskKind, &v.VariantKey, &v.RunID, &v.GraphID, &v.NodeKey, &v.InputDigest, &v.SpecDigest, &v.Ordinal, &v.CreatedAt, &production, &v.NodeKind)
	if errors.Is(err, sql.ErrNoRows) {
		return media.WorkVersion{}, false, nil
	}
	v.CreatedAt = v.CreatedAt.UTC()
	if err == nil && len(production) > 0 {
		err = json.Unmarshal(production, &v.ProductionRange)
	}
	return v, err == nil, err
}
func (s *Store) FindVersionByOrigin(ctx context.Context, wid, graph, key string) (media.WorkVersion, bool, error) {
	return scanVersion(s.tx.QueryRowContext(ctx, `SELECT `+versionColumns+versionFrom+` WHERE v.workspace_id=$1 AND v.graph_id=$2 AND v.node_key=$3`, wid, graph, key))
}
func (s *Store) LockOrCreateWork(ctx context.Context, w media.Work) (media.Work, error) {
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO works(id,workspace_id,project_id,request_id,video_task_id,task_kind,variant_key,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(workspace_id,video_task_id) DO NOTHING`, w.ID, w.WorkspaceID, w.ProjectID, w.RequestID, w.TaskID, w.TaskKind, w.VariantKey, w.CreatedAt); err != nil {
		return media.Work{}, err
	}
	var out media.Work
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,workspace_id::text,project_id::text,request_id::text,video_task_id::text,task_kind,variant_key,created_at FROM works WHERE workspace_id=$1 AND video_task_id=$2 FOR UPDATE`, w.WorkspaceID, w.TaskID).Scan(&out.ID, &out.WorkspaceID, &out.ProjectID, &out.RequestID, &out.TaskID, &out.TaskKind, &out.VariantKey, &out.CreatedAt)
	out.CreatedAt = out.CreatedAt.UTC()
	return out, err
}
func (s *Store) NextWorkOrdinal(ctx context.Context, wid, work string) (int64, error) {
	var max int64
	if err := s.tx.QueryRowContext(ctx, `SELECT COALESCE(max(ordinal),0) FROM work_versions WHERE workspace_id=$1 AND work_id=$2`, wid, work).Scan(&max); err != nil {
		return 0, err
	}
	if max == math.MaxInt64 {
		return 0, kernel.ErrConflict
	}
	return max + 1, nil
}
func (s *Store) InsertWorkVersion(ctx context.Context, v media.WorkVersion) error {
	if v.ProductionRange != (media.ProductionRange{}) {
		raw, err := json.Marshal(v.ProductionRange)
		if err != nil {
			return err
		}
		_, err = s.tx.ExecContext(ctx, `INSERT INTO work_versions(id,workspace_id,work_id,project_id,request_id,video_task_id,compose_job_id,ordinal,run_id,graph_id,node_key,input_digest,spec_digest,created_at,production_range,node_kind) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,COALESCE(NULLIF($16,''),'compose'))`, v.ID, v.WorkspaceID, v.WorkID, v.ProjectID, v.RequestID, v.TaskID, v.ComposeJobID, v.Ordinal, v.RunID, v.GraphID, v.NodeKey, v.InputDigest, v.SpecDigest, v.CreatedAt, raw, v.NodeKind)
		return err
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO work_versions(id,workspace_id,work_id,project_id,request_id,video_task_id,compose_job_id,ordinal,run_id,graph_id,node_key,input_digest,spec_digest,created_at,node_kind) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,COALESCE(NULLIF($15,''),'compose'))`, v.ID, v.WorkspaceID, v.WorkID, v.ProjectID, v.RequestID, v.TaskID, v.ComposeJobID, v.Ordinal, v.RunID, v.GraphID, v.NodeKey, v.InputDigest, v.SpecDigest, v.CreatedAt, v.NodeKind)
	return err
}

var _ media.VersionStore = (*Store)(nil)
