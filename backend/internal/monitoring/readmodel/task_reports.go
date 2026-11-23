package monitoringreadmodel

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/ai"
	aireadmodel "dianying.local/backend/internal/ai/readmodel"
	"dianying.local/backend/internal/billing"
	costreadmodel "dianying.local/backend/internal/billing/readmodel/costs"
	"dianying.local/backend/internal/creation"
	creationreadmodel "dianying.local/backend/internal/creation/readmodel"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring"
	"dianying.local/backend/internal/monitoring/permissions"
	monitoringstore "dianying.local/backend/internal/monitoring/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type AdminSnapshotTransactions interface {
	WithAdminSnapshotTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
	RevalidateAdminTx(context.Context, *sql.Tx, identity.Session, string) error
}

type TaskReportAudit func(context.Context, *sql.Tx, string, string, string, map[string]any) error

func AdminTaskReports(auth AdminSnapshotTransactions, session identity.Session, audit TaskReportAudit) *monitoring.TaskReports {
	bind := func(ctx context.Context, permission string, fn func(monitoring.TaskReportStore) error) error {
		return auth.WithAdminSnapshotTx(ctx, session, permission, func(tx *sql.Tx, actor string) error {
			return fn(&taskReportAccess{
				TaskReports: monitoringstore.NewTaskReports(tx, actor),
				taskReader:  taskReader{spaces: workspacestore.New(tx), tasks: creationreadmodel.TaskQueries(tx)},
				tx:          tx, auth: auth, session: session, actor: actor, audit: audit,
			})
		})
	}
	return monitoring.NewTaskReports(bind)
}

type taskReportAccess struct {
	*monitoringstore.TaskReports
	taskReader
	tx      *sql.Tx
	auth    AdminSnapshotTransactions
	session identity.Session
	actor   string
	audit   TaskReportAudit
}

func (r *taskReportAccess) AuthorizeTaskReportCosts(ctx context.Context) error {
	return r.auth.RevalidateAdminTx(ctx, r.tx, r.session, permissions.CostRead)
}

func (r *taskReportAccess) AuthorizeTaskReportExport(ctx context.Context, costs bool) error {
	if err := r.auth.RevalidateAdminTx(ctx, r.tx, r.session, permissions.VideoTaskRead); err != nil {
		return err
	}
	if costs {
		return r.AuthorizeTaskReportCosts(ctx)
	}
	return nil
}

func (r *taskReportAccess) AuditTaskReportExport(ctx context.Context, id string, details map[string]any) error {
	if r.audit == nil {
		return monitoring.ErrUnavailable
	}
	return r.audit(ctx, r.tx, r.actor, id, "task_report.export", details)
}

func (r *taskReportAccess) AuditTaskReportCosts(ctx context.Context, id string, details map[string]any) error {
	if r.audit == nil {
		return monitoring.ErrUnavailable
	}
	return r.audit(ctx, r.tx, r.actor, id, "task_report.cost_read", details)
}

func reportTaskSelection(items []monitoring.TaskReportItem) []workflow.CostReportTask {
	tasks := make([]workflow.CostReportTask, 0, len(items))
	for _, item := range items {
		tasks = append(tasks, workflow.CostReportTask{WorkspaceID: item.WorkspaceID, TaskID: item.ID})
	}
	return tasks
}

func (r *taskReportAccess) TaskReportTimingSource(ctx context.Context, items []monitoring.TaskReportItem, asOf time.Time, limit int) (monitoring.TaskReportTimingSource, error) {
	source, err := readTaskTimingSource(ctx, r.tx, r.tasks, items, asOf, limit)
	if errors.Is(err, errTaskTimingLimit) {
		return source, kernel.ErrInvalid
	}
	return source, err
}

var errTaskTimingLimit = errors.New("task timing fact limit exceeded")

func readTaskTimingSource(ctx context.Context, tx *sql.Tx, queries creation.TaskQueries, items []monitoring.TaskReportItem, asOf time.Time, limit int) (monitoring.TaskReportTimingSource, error) {
	var source monitoring.TaskReportTimingSource
	runs, err := workflowstore.NewCostQueries(tx).ReadCostReportRuns(ctx, reportTaskSelection(items), asOf, limit+1)
	if err != nil {
		return source, err
	}
	if len(runs) > limit {
		return source, errTaskTimingLimit
	}
	keys := make([]workflow.ReportRunKey, 0, len(runs))
	for _, run := range runs {
		keys = append(keys, workflow.ReportRunKey{WorkspaceID: run.WorkspaceID, RunID: run.RunID})
	}
	facts, err := workflowstore.NewTimingQueries(tx).ReadJobTiming(ctx, keys, asOf, limit+1)
	if err != nil {
		return source, err
	}
	if len(facts) > limit {
		return source, errTaskTimingLimit
	}
	tasks := make([]creation.TaskTimingKey, 0, len(items))
	for _, item := range items {
		tasks = append(tasks, creation.TaskTimingKey{WorkspaceID: item.WorkspaceID, TaskID: item.ID})
	}
	remaining := limit - len(facts)
	outcomes, err := queries.TaskTimingEvents(ctx, tasks, asOf, remaining+1)
	if err != nil {
		return source, err
	}
	if len(outcomes) > remaining {
		return source, errTaskTimingLimit
	}
	remaining -= len(outcomes)
	aiRuns := make([]ai.CostReportRun, 0, len(runs))
	for _, run := range runs {
		aiRuns = append(aiRuns, ai.CostReportRun{WorkspaceID: run.WorkspaceID, RunID: run.RunID})
	}
	provider, err := aireadmodel.NewProviderTimingQueries(tx).ReadProviderTiming(ctx, aiRuns, asOf, remaining+1)
	if err != nil {
		return source, err
	}
	if len(provider) > remaining {
		return source, errTaskTimingLimit
	}
	return monitoring.TaskReportTimingSource{Runs: runs, Jobs: facts, Outcomes: outcomes, Provider: provider}, nil
}

func (r *taskReportAccess) TaskReportCostSource(ctx context.Context, items []monitoring.TaskReportItem, asOf time.Time, limit int) (monitoring.TaskReportCostSource, error) {
	return readTaskCostSource(ctx, r.tx, items, asOf, limit)
}

func readTaskCostSource(ctx context.Context, tx *sql.Tx, items []monitoring.TaskReportItem, asOf time.Time, limit int) (monitoring.TaskReportCostSource, error) {
	byWorkspace := make(map[string]*billing.TaskCostScope)
	for _, item := range items {
		scope := byWorkspace[item.WorkspaceID]
		if scope == nil {
			scope = &billing.TaskCostScope{WorkspaceID: item.WorkspaceID}
			byWorkspace[item.WorkspaceID] = scope
		}
		scope.TaskIDs = append(scope.TaskIDs, item.ID)
	}
	runs, err := workflowstore.NewCostQueries(tx).ReadCostReportRuns(ctx, reportTaskSelection(items), asOf, limit+1)
	if err != nil {
		return monitoring.TaskReportCostSource{}, err
	}
	if len(runs) > limit {
		return monitoring.TaskReportCostSource{}, kernel.ErrInvalid
	}
	aiRuns := make([]ai.CostReportRun, 0, len(runs))
	for _, run := range runs {
		aiRuns = append(aiRuns, ai.CostReportRun{WorkspaceID: run.WorkspaceID, RunID: run.RunID})
		if run.OwnsCredits {
			scope := byWorkspace[run.WorkspaceID]
			scope.UnitIDs = append(scope.UnitIDs, run.UnitID)
		}
	}
	attempts, err := aireadmodel.NewCostQueries(tx).ReadCostReportAttempts(ctx, aiRuns, asOf, limit+1)
	if err != nil {
		return monitoring.TaskReportCostSource{}, err
	}
	if len(attempts) > limit {
		return monitoring.TaskReportCostSource{}, kernel.ErrInvalid
	}
	for _, attempt := range attempts {
		scope := byWorkspace[attempt.WorkspaceID]
		scope.AttemptIDs = append(scope.AttemptIDs, attempt.AttemptID)
	}
	scopes := make([]billing.TaskCostScope, 0, len(byWorkspace))
	for _, scope := range byWorkspace {
		scopes = append(scopes, *scope)
	}
	report, err := billing.ReadTaskCostReportTx(ctx, costreadmodel.NewCostQueries(tx), scopes, asOf, limit)
	if errors.Is(err, billing.ErrCostReportLimit) {
		return monitoring.TaskReportCostSource{}, kernel.ErrInvalid
	}
	return monitoring.TaskReportCostSource{Costs: report, Runs: runs, Attempts: attempts}, err
}

func (r *taskReportAccess) TaskReportItems(ctx context.Context, filter monitoring.TaskCohort, windows []monitoring.TaskCreationWindow, readAt time.Time, limit int) ([]monitoring.TaskReportItem, error) {
	facts, err := r.tasks.TaskOutcomeRows(ctx, filter.WorkspaceID, taskSourceWindows(windows), filter.AsOf, readAt, limit, filter.Filters)
	if err != nil {
		return nil, err
	}
	rows := make([]monitoring.TaskReportItem, 0, len(facts))
	for _, fact := range facts {
		rows = append(rows, monitoring.TaskReportItem{
			ID: fact.ID, WorkspaceID: fact.WorkspaceID, ProjectID: fact.ProjectID, CreatedAt: fact.CreatedAt,
			Outcome: fact.Outcome, OutcomeRevision: fact.Revision, OutcomeAt: fact.OutcomeAt,
		})
	}
	return rows, nil
}

func (r *taskReportAccess) TaskReportSummary(ctx context.Context, filter monitoring.TaskCohort, windows []monitoring.TaskCreationWindow, readAt time.Time) (monitoring.TaskOutcomeSummary, error) {
	return r.countTaskOutcomes(ctx, filter, windows, &readAt)
}
