package monitoringreadmodel

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/creation"
	creationreadmodel "dianying.local/backend/internal/creation/readmodel"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/monitoring"
	"dianying.local/backend/internal/monitoring/permissions"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

func AdminTasks(auth AdminSnapshotTransactions, session identity.Session, audit TaskReportAudit) *monitoring.Tasks {
	if auth == nil {
		return monitoring.NewTasks(nil, session.UserID)
	}
	return monitoring.NewTasks(func(ctx context.Context, permission string, fn func(monitoring.TaskReader) error) error {
		return auth.WithAdminSnapshotTx(ctx, session, permission, func(tx *sql.Tx, actor string) error {
			return fn(&taskReader{tx: tx, spaces: workspacestore.New(tx), tasks: creationreadmodel.TaskQueries(tx), timeline: creationreadmodel.TaskTimeline(tx),
				authorizeCost: func(ctx context.Context) error { return auth.RevalidateAdminTx(ctx, tx, session, permissions.CostRead) },
				actor:         actor, audit: audit,
				authorizeAttempts: func(ctx context.Context) error {
					return auth.RevalidateAdminTx(ctx, tx, session, permissions.AICallRead)
				}})
		})
	}, session.UserID)
}

type taskReader struct {
	tx                *sql.Tx
	spaces            workspace.ExistenceReader
	tasks             creation.TaskQueries
	timeline          creation.TaskTimelineQueries
	authorizeAttempts func(context.Context) error
	authorizeCost     func(context.Context) error
	actor             string
	audit             TaskReportAudit
}

func (r *taskReader) WorkspaceExists(ctx context.Context, wid string) (bool, error) {
	return r.spaces.WorkspaceExists(ctx, wid)
}
func (r *taskReader) CountTaskOutcomes(ctx context.Context, filter monitoring.TaskCohort) (monitoring.TaskOutcomeSummary, error) {
	return r.countTaskOutcomes(ctx, filter, filter.Windows, nil)
}

func (r *taskReader) countTaskOutcomes(ctx context.Context, filter monitoring.TaskCohort, windows []monitoring.TaskCreationWindow, readAt *time.Time) (monitoring.TaskOutcomeSummary, error) {
	out, err := r.tasks.CountTaskOutcomes(ctx, filter.WorkspaceID, taskSourceWindows(windows), filter.AsOf, readAt, filter.Filters)
	if err != nil {
		return monitoring.TaskOutcomeSummary{}, err
	}
	return monitoring.NewTaskOutcomeSummary(out), nil
}
func (r *taskReader) ListTasks(ctx context.Context, request monitoring.TaskListRequest, windows []monitoring.TaskCreationWindow, after *monitoring.TaskPosition, limit int) ([]monitoring.TaskSummary, time.Time, error) {
	var position *creation.TaskListPosition
	if after != nil {
		position = &creation.TaskListPosition{CreatedAt: after.CreatedAt, ID: after.ID}
	}
	result, err := r.tasks.ListTasks(ctx, creation.TaskListQuery{
		WorkspaceID: request.WorkspaceID, Windows: taskSourceWindows(windows), Filters: request.Filters,
		After: position, Limit: limit, IncludeBatchParents: request.IncludeBatchParents,
	})
	if err != nil {
		return nil, time.Time{}, err
	}
	out := make([]monitoring.TaskSummary, 0, len(result.Items))
	for _, item := range result.Items {
		out = append(out, taskSummary(item))
	}
	if !request.IncludeBatchParents && len(out) > 0 {
		if err := r.setListSpecifications(ctx, out, result.Items); err != nil {
			return nil, time.Time{}, err
		}
		if err := r.setListTimings(ctx, out, result.ReadAt); err != nil {
			return nil, time.Time{}, err
		}
	}
	return out, result.ReadAt, nil
}

func (r *taskReader) setListSpecifications(ctx context.Context, tasks []monitoring.TaskSummary, items []creation.TaskMetadata) error {
	scopes := make([]workflow.TaskProductionScope, 0, len(items))
	for _, item := range items {
		if item.ExecutionPhase == "production" {
			scopes = append(scopes, workflow.TaskProductionScope{
				WorkspaceID: item.WorkspaceID, ProjectID: item.ProjectID, TaskID: item.ID,
				RunID: item.ScopeRunID, RootJobID: item.ScopeRootID, Kind: item.ScopeKind,
			})
		}
	}
	specs, err := workflowstore.New(r.tx).ReadTaskProductionSpecifications(ctx, scopes)
	if err != nil {
		return err
	}
	for i := range tasks {
		if spec, found := specs[tasks[i].ID]; found {
			tasks[i].Specification = &spec
		}
	}
	return nil
}

func (r *taskReader) setListTimings(ctx context.Context, tasks []monitoring.TaskSummary, asOf time.Time) error {
	items := make([]monitoring.TaskReportItem, 0, len(tasks))
	for _, task := range tasks {
		outcome := "unfinished"
		switch task.Status {
		case "succeeded", "failed", "canceled", "user_not_continued":
			outcome = task.Status
		}
		items = append(items, monitoring.TaskReportItem{
			ID: task.ID, WorkspaceID: task.WorkspaceID, CreatedAt: task.CreatedAt,
			Outcome: outcome, OutcomeAt: task.EndedAt,
		})
	}
	source, err := readTaskTimingSource(ctx, r.tx, r.tasks, items, asOf, monitoring.MaxTaskTimingFacts)
	if errors.Is(err, errTaskTimingLimit) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := monitoring.SetTaskTimings(items, source, asOf); err != nil {
		return err
	}
	execution := make(map[workflow.CostReportTask]bool, len(tasks))
	for _, run := range source.Runs {
		execution[run.CostReportTask] = true
	}
	for i, item := range items {
		task := &tasks[i]
		task.Timing = item.Timing
		key := workflow.CostReportTask{WorkspaceID: task.WorkspaceID, TaskID: task.ID}
		waiting := task.Status == "awaiting_confirmation" || task.Status == "awaiting_input"
		if !execution[key] && (!waiting || task.ConfirmedAt != nil) {
			task.Timing.QueueMs = nil
			task.Timing.ExecutionMs = nil
			task.Timing.ProviderWaitMs = nil
		}
	}
	return nil
}

func (r *taskReader) ReadTaskTimeline(ctx context.Context, id string, after *creation.TaskTimelinePosition, limit int) (monitoring.TaskTimeline, error) {
	authErr := r.authorizeAttempts(ctx)
	if authErr != nil && !errors.Is(authErr, identity.ErrForbidden) {
		return monitoring.TaskTimeline{}, authErr
	}
	includeAttempts := authErr == nil
	facts, err := r.timeline.ReadTaskTimeline(ctx, id, after, limit, includeAttempts)
	if err != nil {
		return monitoring.TaskTimeline{}, err
	}
	return monitoring.TaskTimeline{Task: taskSummary(facts.Task), Events: facts.Events, ReadAt: facts.ReadAt, AttemptsVisible: includeAttempts}, nil
}

func taskSummary(item creation.TaskMetadata) monitoring.TaskSummary {
	return monitoring.TaskSummary{
		ID: item.ID, WorkspaceID: item.WorkspaceID, ProjectID: item.ProjectID, RequestID: item.RequestID,
		ParentTaskID: item.ParentTaskID, VariantKey: item.VariantKey, Kind: item.Kind, CountsAsVideo: item.Kind == "single" || item.Kind == "variant",
		SkillVersionID: item.SkillVersionID, WorkflowType: item.WorkflowType, Status: item.Status, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
		ActorID: item.ActorID, ExecutionPhase: item.ExecutionPhase, FailureCause: item.FailureCause,
		ConfirmedAt: item.ConfirmedAt, EndedAt: item.EndedAt,
	}
}

func taskSourceWindows(windows []monitoring.TaskCreationWindow) []creation.TaskCreationWindow {
	out := make([]creation.TaskCreationWindow, 0, len(windows))
	for _, window := range windows {
		out = append(out, creation.TaskCreationWindow{From: window.From, Before: window.Before})
	}
	return out
}
