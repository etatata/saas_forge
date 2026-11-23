package workflowstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	"encoding/json"
	"errors"
)

func (s *Store) FindBudgetRun(ctx context.Context, wid, task, unit string) (workflow.Run, error) {
	var out workflow.Run
	e := s.tx.QueryRowContext(ctx, `SELECT id::text,project_id::text,workflow_type FROM workflow_runs WHERE workspace_id=$1 AND video_task_id=$2 AND billing_unit_id=$3 AND status IN ('queued','running') FOR UPDATE`, wid, task, unit).Scan(&out.ID, &out.ProjectID, &out.WorkflowType)
	if errors.Is(e, sql.ErrNoRows) {
		e = kernel.ErrConflict
	}
	return out, e
}
func (s *Store) FindStoryboardProduction(ctx context.Context, wid, task, revision string) (workflow.StoryboardProduction, bool, error) {
	var p workflow.StoryboardProduction
	var basis []byte
	e := s.tx.QueryRowContext(ctx, `SELECT id::text,workspace_id::text,project_id::text,video_task_id::text,run_id::text,job_id::text,budget_id::text,document_revision::text,document_digest,snapshot,created_at,to_jsonb(r)->'production_scope',to_jsonb(r)->'preview_basis' FROM workflow_storyboard_releases r WHERE workspace_id=$1 AND video_task_id=$2 AND document_revision=$3`, wid, task, revision).Scan(&p.ID, &p.WorkspaceID, &p.ProjectID, &p.VideoTaskID, &p.RunID, &p.JobID, &p.BudgetID, &p.Revision, &p.Digest, &p.Snapshot, &p.CreatedAt, (*productionScopeScanner)(&p.Production), &basis)
	if errors.Is(e, sql.ErrNoRows) {
		return p, false, nil
	}
	if e == nil && len(basis) != 0 {
		e = json.Unmarshal(basis, &p.PreviewBasis)
	}
	return p, e == nil, e
}
func (s *Store) InsertStoryboardJob(ctx context.Context, p workflow.StoryboardProduction) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO workflow_jobs(id,workspace_id,run_id,job_key,kind,created_at,next_run_at) VALUES($1,$2,$3,$4,'storyboard_production',$5,$5)`, p.JobID, p.WorkspaceID, p.RunID, "storyboard:"+p.ID, p.CreatedAt)
	return e
}
func (s *Store) InsertStoryboardProduction(ctx context.Context, p workflow.StoryboardProduction) error {
	var production any
	if p.Production != (workflow.ProductionScope{}) {
		raw, err := json.Marshal(p.Production)
		if err != nil {
			return err
		}
		production = raw
	}
	if p.PreviewBasis != nil {
		basis, err := json.Marshal(p.PreviewBasis)
		if err != nil {
			return err
		}
		_, err = s.tx.ExecContext(ctx, `INSERT INTO workflow_storyboard_releases(id,workspace_id,project_id,video_task_id,run_id,job_id,budget_id,document_revision,document_digest,snapshot,created_at,production_scope,preview_basis) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, p.ID, p.WorkspaceID, p.ProjectID, p.VideoTaskID, p.RunID, p.JobID, p.BudgetID, p.Revision, p.Digest, p.Snapshot, p.CreatedAt, production, basis)
		return err
	}
	if production != nil {
		_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_storyboard_releases(id,workspace_id,project_id,video_task_id,run_id,job_id,budget_id,document_revision,document_digest,snapshot,created_at,production_scope) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, p.ID, p.WorkspaceID, p.ProjectID, p.VideoTaskID, p.RunID, p.JobID, p.BudgetID, p.Revision, p.Digest, p.Snapshot, p.CreatedAt, production)
		return err
	}
	_, e := s.tx.ExecContext(ctx, `INSERT INTO workflow_storyboard_releases(id,workspace_id,project_id,video_task_id,run_id,job_id,budget_id,document_revision,document_digest,snapshot,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, p.ID, p.WorkspaceID, p.ProjectID, p.VideoTaskID, p.RunID, p.JobID, p.BudgetID, p.Revision, p.Digest, p.Snapshot, p.CreatedAt)
	return e
}
func (s *Store) AppendStoryboardReady(ctx context.Context, p workflow.StoryboardProduction) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO workflow_outbox(id,workspace_id,run_id,job_id,kind,occurred_at) VALUES($1,$2,$3,$4,'storyboard_ready',$5)`, kernel.NewID(), p.WorkspaceID, p.RunID, p.JobID, p.CreatedAt)
	return e
}

var _ workflow.StoryboardProductionStore = (*Store)(nil)

func (s *Store) FindStoryboardAction(ctx context.Context, wid string, a workflow.StoryboardAction) (workflow.StoryboardProduction, bool, error) {
	var task, revision, digest string
	e := s.tx.QueryRowContext(ctx, `SELECT r.video_task_id::text,r.document_revision::text,a.request_digest FROM workflow_storyboard_actions a JOIN workflow_storyboard_releases r ON r.workspace_id=a.workspace_id AND r.id=a.release_id WHERE a.workspace_id=$1 AND a.actor_id=$2 AND a.key_digest=$3`, wid, a.ActorID, a.KeyDigest).Scan(&task, &revision, &digest)
	if errors.Is(e, sql.ErrNoRows) {
		return workflow.StoryboardProduction{}, false, nil
	}
	if e != nil {
		return workflow.StoryboardProduction{}, false, e
	}
	if digest != a.RequestDigest {
		return workflow.StoryboardProduction{}, false, kernel.ErrConflict
	}
	return s.FindStoryboardProduction(ctx, wid, task, revision)
}
func (s *Store) InsertStoryboardAction(ctx context.Context, wid string, a workflow.StoryboardAction, id string) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO workflow_storyboard_actions(workspace_id,actor_id,key_digest,request_digest,release_id) VALUES($1,$2,$3,$4,$5)`, wid, a.ActorID, a.KeyDigest, a.RequestDigest, id)
	return e
}
