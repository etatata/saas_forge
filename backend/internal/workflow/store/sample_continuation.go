package workflowstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func scanSampleContinuation(row *sql.Row) (workflow.SampleContinuation, bool, error) {
	var c workflow.SampleContinuation
	var raw []byte
	if err := row.Scan(&raw); errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	} else if err != nil {
		return c, false, err
	}
	err := json.Unmarshal(raw, &c)
	return c, err == nil, err
}

func (s *Store) FindSampleContinuationAction(ctx context.Context, wid, actor, action string) (workflow.SampleContinuation, bool, error) {
	return scanSampleContinuation(s.tx.QueryRowContext(ctx, `SELECT c.document FROM workflow_sample_continuation_actions a
 JOIN workflow_sample_continuations c ON c.workspace_id=a.workspace_id AND c.id=a.continuation_id
 WHERE a.workspace_id=$1 AND a.actor_id=$2 AND a.action_id=$3`, wid, actor, action))
}

func (s *Store) FindSampleContinuationRelease(ctx context.Context, wid, release string) (workflow.SampleContinuation, bool, error) {
	return scanSampleContinuation(s.tx.QueryRowContext(ctx, `SELECT document FROM workflow_sample_continuations WHERE workspace_id=$1 AND release_id=$2`, wid, release))
}

func (s *Store) findSampleContinuationGraph(ctx context.Context, wid, id, graph string) (workflow.SampleContinuation, bool, error) {
	return scanSampleContinuation(s.tx.QueryRowContext(ctx, `SELECT document FROM workflow_sample_continuations WHERE workspace_id=$1 AND id=$2 AND graph_id=$3`, wid, id, graph))
}

func (s *Store) readSampleContinuationCommand(ctx context.Context, j workflow.LeasedJob, root, continuation string, out workflow.ExecutionCommand) (workflow.ExecutionCommand, error) {
	c, found, err := s.findSampleContinuationGraph(ctx, j.WorkspaceID, continuation, out.GraphID)
	if err != nil {
		return out, err
	}
	if !found || c.ID != continuation || c.Source.ProjectID != out.ProjectID || c.Source.TaskID != j.VideoTaskID || c.Source.SampleJobID != root || out.RepairID != "" {
		return out, kernel.ErrConflict
	}
	release, found, err := s.FindStoryboardProduction(ctx, j.WorkspaceID, j.VideoTaskID, c.Source.DocumentRevision)
	if err != nil {
		return out, err
	}
	if !found || release.ID != c.Source.ReleaseID || release.RunID != j.RunID || release.Digest != c.Source.DocumentDigest || release.Production != c.Source.Production {
		return out, kernel.ErrConflict
	}
	out.SampleContinuation, out.Production, out.Storyboard = &c, release.Production, release.Snapshot
	return out, nil
}

func (s *Store) InsertSampleContinuation(ctx context.Context, c workflow.SampleContinuation) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	in := c.Source
	_, err = s.tx.ExecContext(ctx, `INSERT INTO workflow_sample_continuations
 (id,workspace_id,actor_id,release_id,sample_graph_id,sample_version_id,sample_job_id,sample_result_id,
 file_id,file_version_id,file_sha256,graph_id,plan_digest,document,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		c.ID, in.WorkspaceID, c.ActorID, in.ReleaseID, in.SampleGraphID, in.SampleVersionID, in.SampleJobID, in.SampleResultID,
		in.Sample.FileID, in.Sample.VersionID, in.Sample.SHA256, c.GraphID, c.PlanDigest, raw, c.CreatedAt)
	return err
}

func (s *Store) InsertSampleContinuationAction(ctx context.Context, wid, actor, action, id string) error {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_sample_continuation_actions(workspace_id,actor_id,action_id,continuation_id)
 VALUES($1,$2,$3,$4) ON CONFLICT (workspace_id,actor_id,action_id) DO NOTHING`, wid, actor, action, id)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err == nil && rows != 1 {
		return kernel.ErrConflict
	}
	return err
}

func (s *Store) hydrateSampleContinuationScope(ctx context.Context, g *workflow.DAG) error {
	if g.Scope.ContinuationID == "" {
		return nil
	}
	p := &g.Scope
	c, found, err := scanSampleContinuation(s.tx.QueryRowContext(ctx, `SELECT document FROM workflow_sample_continuations WHERE workspace_id=$1 AND id=$2`, p.WorkspaceID, p.ContinuationID))
	if err != nil {
		return err
	}
	in := c.Source
	if !found || c.GraphID != g.ID || c.PlanDigest != g.PlanDigest || in.TaskID != p.TaskID || in.ProjectID != p.ProjectID ||
		in.SampleJobID != g.RootJobID || in.SampleResultID != g.RootResultID || in.Production.UnitID != p.UnitID {
		return kernel.ErrConflict
	}
	p.CommandKind, p.CommandID = workflow.SampleContinuationCommand, c.ID
	p.CommandRevision, p.CommandDigest, p.ProjectRevision = in.DocumentRevision, in.DocumentDigest, in.ProjectRevision
	p.Production = in.Production
	return nil
}

var _ workflow.SampleContinuationStore = (*Store)(nil)
