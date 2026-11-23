package creationstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"errors"
)

type PublishedStageOutput struct {
	Output   creation.StageOutput
	ResultID string
}

func (s *Store) ListTaskStageOutputs(ctx context.Context, wid, task string) ([]PublishedStageOutput, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT s.job_id::text,p.result_id::text FROM creation_stage_outputs s JOIN creation_stage_publications p ON p.workspace_id=s.workspace_id AND p.output_id=s.id WHERE s.workspace_id=$1 AND s.task_id=$2 ORDER BY s.created_at,s.id LIMIT 1000`, wid, task)
	if e != nil {
		return nil, e
	}
	type source struct{ job, result string }
	sources := []source{}
	for rows.Next() {
		var x source
		if e = rows.Scan(&x.job, &x.result); e != nil {
			rows.Close()
			return nil, e
		}
		sources = append(sources, x)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	out := []PublishedStageOutput{}
	for _, x := range sources {
		r, found, e := s.FindStageOutput(ctx, wid, x.job)
		if e != nil {
			return nil, e
		}
		if !found {
			return nil, creation.ErrUnavailable
		}
		out = append(out, PublishedStageOutput{Output: r, ResultID: x.result})
	}
	return out, nil
}
func (s *Store) StageConsumed(ctx context.Context, wid, output string) (bool, error) {
	var found bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM creation_stage_consumptions WHERE workspace_id=$1 AND output_id=$2)`, wid, output).Scan(&found)
	return found, e
}
func (s *Store) ConsumeStageOutput(ctx context.Context, r creation.StageOutput, result string) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO creation_stage_consumptions(workspace_id,job_id,output_id,result_id) VALUES($1,$2,$3,$4)`, r.WorkspaceID, r.JobID, r.ID, result)
	return e
}
func (s *Store) FindGeneratedDocumentOrigin(ctx context.Context, wid, document string) (string, bool, error) {
	var id string
	e := s.tx.QueryRowContext(ctx, `SELECT script_output_id::text FROM creation_generated_document_origins WHERE workspace_id=$1 AND document_id=$2`, wid, document).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return "", false, nil
	}
	return id, e == nil, e
}
func (s *Store) InsertGeneratedDocumentOrigin(ctx context.Context, r creation.StageOutput, doc creation.StoryboardDocument) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO creation_generated_document_origins(workspace_id,project_id,document_id,script_output_id) VALUES($1,$2,$3,$4)`, r.WorkspaceID, r.ProjectID, doc.ID, r.ID)
	return e
}

var _ creation.GeneratedPreviewStore = (*Store)(nil)

func (s *Store) SuppressStageOutput(ctx context.Context, r creation.StageOutput, result, controlEvent string) error {
	return s.SuppressStageOrigin(ctx, creation.StageConsumptionOrigin{ID: r.ID, WorkspaceID: r.WorkspaceID, ProjectID: r.ProjectID, TaskID: r.TaskID, RequestID: r.RequestID, RunID: r.RunID, JobID: r.JobID, AttemptID: r.AttemptID, ResultID: result, Kind: r.Kind}, controlEvent)
}
func (s *Store) ListUnconsumedStageOrigins(ctx context.Context, wid, task string) ([]creation.StageConsumptionOrigin, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT o.id::text,o.workspace_id::text,o.project_id::text,o.task_id::text,o.request_id::text,o.run_id::text,o.job_id::text,o.attempt_id::text,p.result_id::text,o.kind FROM creation_stage_outputs o JOIN creation_stage_publications p ON p.workspace_id=o.workspace_id AND p.output_id=o.id WHERE o.workspace_id=$1 AND o.task_id=$2 AND NOT EXISTS(SELECT 1 FROM creation_stage_consumptions c WHERE c.workspace_id=o.workspace_id AND c.output_id=o.id) ORDER BY o.created_at,o.id LIMIT 1001`, wid, task)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []creation.StageConsumptionOrigin{}
	for rows.Next() {
		var x creation.StageConsumptionOrigin
		if e = rows.Scan(&x.ID, &x.WorkspaceID, &x.ProjectID, &x.TaskID, &x.RequestID, &x.RunID, &x.JobID, &x.AttemptID, &x.ResultID, &x.Kind); e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if len(out) > 1000 {
		return nil, kernel.ErrConflict
	}
	return out, nil
}
func (s *Store) SuppressStageOrigin(ctx context.Context, r creation.StageConsumptionOrigin, controlEvent string) error {
	var job, result, outcome string
	var proof sql.NullString
	e := s.tx.QueryRowContext(ctx, `SELECT job_id::text,result_id::text,outcome,control_event_id::text FROM creation_stage_consumptions WHERE workspace_id=$1 AND output_id=$2`, r.WorkspaceID, r.ID).Scan(&job, &result, &outcome, &proof)
	if e == nil {
		if job != r.JobID || result != r.ResultID || (outcome == "control_closed" && proof.String != controlEvent) {
			return kernel.ErrConflict
		}
		return nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO creation_stage_consumptions(workspace_id,job_id,output_id,result_id,outcome,control_event_id) VALUES($1,$2,$3,$4,'control_closed',$5)`, r.WorkspaceID, r.JobID, r.ID, r.ResultID, controlEvent)
	return e
}
