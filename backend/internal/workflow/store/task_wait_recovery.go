package workflowstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func (s *Store) ReadTaskWaitRecoveryCommand(ctx context.Context, wid, run, root string) (workflow.TaskWaitRecoveryCommand, error) {
	var out workflow.TaskWaitRecoveryCommand
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,project_id::text,video_task_id::text,expiry_event_id::text,
 billing_unit_id::text,confirmation_id::text,run_id::text,root_job_id::text,actor_id::text,action_digest,created_at,quote_scope
 FROM workflow_task_wait_recovery_inputs WHERE workspace_id=$1 AND run_id=$2 AND root_job_id=$3`, wid, run, root).
		Scan(&out.WorkspaceID, &out.ProjectID, &out.TaskID, &out.ExpiryEventID, &out.UnitID, &out.ConfirmationID,
			&out.RunID, &out.RootJobID, &out.ActorID, &out.ActionDigest, &out.CreatedAt, &out.QuoteScope)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	out.CreatedAt = out.CreatedAt.UTC()
	return out, err
}

func (s *Store) ListSampleWaitRecoveryRoots(ctx context.Context, wid, project string) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT c.root_job_id::text FROM workflow_task_wait_recovery_inputs c
 CROSS JOIN LATERAL workflow_task_wait_recovery_origin(c.workspace_id,c.run_id,c.root_job_id) origin
 WHERE c.workspace_id=$1 AND c.project_id=$2 AND origin.quote_scope#>'{storyboard,sample}' IS NOT NULL
 UNION ALL SELECT r.job_id::text FROM workflow_sample_continuations c
 JOIN workflow_storyboard_releases r ON r.workspace_id=c.workspace_id AND r.id=c.release_id
 WHERE r.workspace_id=$1 AND r.project_id=$2`, wid, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var roots []string
	for rows.Next() {
		var root string
		if err := rows.Scan(&root); err != nil {
			return nil, err
		}
		roots = append(roots, root)
	}
	return roots, rows.Err()
}

func (s *Store) ListTaskWaitSourceJobs(ctx context.Context, wid string, source workflow.TaskWaitRecoverySource, keys []string) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT DISTINCT n.job_id::text FROM workflow_dag_cycle_nodes n
 WHERE n.workspace_id=$1 AND n.graph_id=$2 AND n.run_id=$3 AND n.cycle<=$4 AND n.node_key=ANY($5)`,
		wid, source.GraphID, source.RunID, source.Cycle, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []string
	for rows.Next() {
		var job string
		if err := rows.Scan(&job); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// ReadTaskWaitRecoveryLineage stops at the first command for the same phase.
// A production command that starts from a recovered preview begins a new chain.
func (s *Store) ReadTaskWaitRecoveryLineage(ctx context.Context, command workflow.TaskWaitRecoveryCommand, terms workflow.TaskWaitRecoveryTerms) ([]workflow.TaskWaitRecoveryLink, error) {
	lineage := []workflow.TaskWaitRecoveryLink{{Command: command, Terms: terms}}
	seen := map[string]bool{command.RunID: true}
	for terms.Continuation != "" {
		source := terms.Source
		if seen[source.RunID] {
			return nil, kernel.ErrConflict
		}
		previous, err := s.ReadTaskWaitRecoveryCommand(ctx, command.WorkspaceID, source.RunID, source.RootJobID)
		if err != nil {
			return nil, err
		}
		if previous.TaskID != command.TaskID || previous.ProjectID != command.ProjectID || previous.ExpiryEventID != source.CommandID || previous.UnitID == command.UnitID {
			return nil, kernel.ErrConflict
		}
		priorTerms, err := previous.Terms()
		if err != nil || priorTerms.IsProduction() != terms.IsProduction() {
			return nil, kernel.ErrConflict
		}
		command, terms = previous, priorTerms
		lineage = append(lineage, workflow.TaskWaitRecoveryLink{Command: command, Terms: terms})
		seen[command.RunID] = true
	}
	return lineage, nil
}

func (s *Store) ReadTaskWaitRecoveryJob(ctx context.Context, wid, run, job string) (workflow.TaskWaitRecoveryJob, error) {
	var out workflow.TaskWaitRecoveryJob
	var root string
	err := s.tx.QueryRowContext(ctx, `SELECT g.root_job_id::text,g.id::text,n.node_key,n.kind
 FROM workflow_dag_cycle_nodes n JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.run_id=n.run_id AND g.id=n.graph_id
 WHERE n.workspace_id=$1 AND n.run_id=$2 AND n.job_id=$3 AND n.reused_result_id IS NULL
 AND n.kind IN ('wait_recovery_keyframe','wait_recovery_video','wait_recovery_compose')`, wid, run, job).
		Scan(&root, &out.GraphID, &out.NodeKey, &out.NodeKind)
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrConflict
	}
	if err != nil {
		return out, err
	}
	out.Command, err = s.ReadTaskWaitRecoveryCommand(ctx, wid, run, root)
	return out, err
}

func (s *Store) hydrateTaskWaitRecoveryScope(ctx context.Context, scope *workflow.DAGScope, root string) error {
	command, err := s.ReadTaskWaitRecoveryCommand(ctx, scope.WorkspaceID, scope.RunID, root)
	if err != nil {
		return err
	}
	if command.TaskID != scope.TaskID || command.ProjectID != scope.ProjectID || command.UnitID != scope.UnitID || command.ConfirmationID != scope.ConfirmationID {
		return kernel.ErrConflict
	}
	terms, err := command.Terms()
	if err != nil {
		return err
	}
	scope.CommandID = command.ExpiryEventID
	scope.CommandRevision = terms.Source.CommandRevision
	scope.CommandDigest = terms.Source.CommandDigest
	if terms.Storyboard != nil {
		scope.CommandRevision = terms.Storyboard.Revision
		scope.CommandDigest = terms.Storyboard.Digest
		if terms.Storyboard.Production != nil {
			scope.Production = *terms.Storyboard.Production
			scope.Production.UnitID = scope.UnitID
		}
	} else if terms.Continuation == "production" {
		release, err := s.ReadTaskWaitRecoveryStoryboard(ctx, command, terms)
		if err != nil {
			return err
		}
		scope.Production = release.Production
		if scope.Production != (workflow.ProductionScope{}) {
			scope.Production.UnitID = scope.UnitID
		}
	}
	return nil
}

func (s *Store) readTaskWaitRecoveryExecutionCommand(ctx context.Context, job workflow.LeasedJob, root string, out workflow.ExecutionCommand) (workflow.ExecutionCommand, error) {
	command, err := s.ReadTaskWaitRecoveryCommand(ctx, job.WorkspaceID, job.RunID, root)
	if err != nil {
		return workflow.ExecutionCommand{}, err
	}
	terms, err := command.Terms()
	if err != nil {
		return workflow.ExecutionCommand{}, err
	}
	out.WaitRecovery = &command
	if !terms.IsProduction() && (terms.Source.CommandKind == "stage_start" || terms.Continuation == "preview") {
		return out, nil
	}
	if !terms.IsProduction() {
		return workflow.ExecutionCommand{}, kernel.ErrConflict
	}
	release, err := s.ReadTaskWaitRecoveryStoryboard(ctx, command, terms)
	if err != nil {
		return workflow.ExecutionCommand{}, err
	}
	out.Storyboard = append(json.RawMessage(nil), release.Snapshot...)
	out.Production = release.Production
	return out, nil
}

func (s *Store) ReadTaskWaitRecoveryStoryboard(ctx context.Context, command workflow.TaskWaitRecoveryCommand, terms workflow.TaskWaitRecoveryTerms) (workflow.StoryboardProduction, error) {
	if terms.Continuation != "" {
		lineage, err := s.ReadTaskWaitRecoveryLineage(ctx, command, terms)
		if err != nil {
			return workflow.StoryboardProduction{}, err
		}
		origin := lineage[len(lineage)-1]
		command, terms = origin.Command, origin.Terms
	}
	if doc := terms.Storyboard; doc != nil {
		var scope workflow.ProductionScope
		if doc.Production != nil {
			scope = *doc.Production
		}
		return workflow.StoryboardProduction{WorkspaceID: command.WorkspaceID, ProjectID: command.ProjectID, VideoTaskID: command.TaskID,
			RunID: command.RunID, JobID: command.RootJobID, Revision: doc.Revision, Digest: doc.Digest, Snapshot: doc.Snapshot, Production: scope}, nil
	}
	source := terms.Source
	release, found, err := s.FindStoryboardProduction(ctx, command.WorkspaceID, command.TaskID, source.CommandRevision)
	if err != nil {
		return release, err
	}
	if !found || release.ID != source.CommandID || release.ProjectID != command.ProjectID || release.RunID != source.RunID ||
		release.JobID != source.RootJobID || release.Digest != source.CommandDigest {
		return workflow.StoryboardProduction{}, kernel.ErrConflict
	}
	return release, nil
}

func (s *Store) FindTaskWaitRecoveryAction(ctx context.Context, wid, actor, digest string) (workflow.TaskWaitRecoveryReceipt, bool, error) {
	var out workflow.TaskWaitRecoveryReceipt
	err := s.tx.QueryRowContext(ctx, `SELECT c.workspace_id::text,r.project_id::text,r.video_task_id::text,c.expiry_event_id::text,
 r.billing_unit_id::text,r.confirmation_id::text,c.run_id::text,c.root_job_id::text,c.actor_id::text,c.action_digest,r.created_at
 FROM workflow_task_wait_recovery_commands c JOIN workflow_runs r ON r.workspace_id=c.workspace_id AND r.id=c.run_id
 WHERE c.workspace_id=$1 AND c.actor_id=$2 AND c.action_digest=$3`, wid, actor, digest).Scan(&out.WorkspaceID, &out.ProjectID,
		&out.TaskID, &out.ExpiryEventID, &out.UnitID, &out.ConfirmationID, &out.RunID, &out.RootJobID, &out.ActorID, &out.ActionDigest, &out.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	out.CreatedAt = out.CreatedAt.UTC()
	return out, err == nil, err
}

func (s *Store) InsertTaskWaitRecoveryCommand(ctx context.Context, r workflow.TaskWaitRecoveryReceipt) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_task_wait_recovery_commands(workspace_id,expiry_event_id,run_id,root_job_id,actor_id,action_digest)
 VALUES($1,$2,$3,$4,$5,$6)`, r.WorkspaceID, r.ExpiryEventID, r.RunID, r.RootJobID, r.ActorID, r.ActionDigest)
	return err
}
