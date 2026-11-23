package monitoringreadmodel

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"dianying.local/backend/internal/ai"
	aireadmodel "dianying.local/backend/internal/ai/readmodel"
	"dianying.local/backend/internal/billing"
	costreadmodel "dianying.local/backend/internal/billing/readmodel/costs"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring"
	"dianying.local/backend/internal/monitoring/permissions"
	monitoringstore "dianying.local/backend/internal/monitoring/store"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func AdminCalls(auth AdminSnapshotTransactions, session identity.Session, audit TaskReportAudit) *monitoring.Calls {
	if auth == nil {
		return monitoring.NewCalls(nil, session.UserID)
	}
	return monitoring.NewCalls(func(ctx context.Context, permission string, callback func(monitoring.CallReader) error) error {
		return auth.WithAdminSnapshotTx(ctx, session, permission, func(tx *sql.Tx, actor string) error {
			return callback(&callAccess{
				CallFacts: aireadmodel.CallQueries(tx), tx: tx, auth: auth, session: session, actor: actor, audit: audit,
			})
		})
	}, session.UserID)
}

func (r *callAccess) AuthorizeCost(ctx context.Context) error {
	return r.auth.RevalidateAdminTx(ctx, r.tx, r.session, permissions.CostRead)
}

func (r *callAccess) ListCallCosts(ctx context.Context, items []ai.SubmittedAttemptListItem, purpose string) (map[string]monitoring.CallListCosts, error) {
	if r.audit == nil {
		return nil, monitoring.ErrUnavailable
	}
	asOf, err := r.readCutoff(ctx, nil)
	if err != nil {
		return nil, err
	}
	scopes := make([]billing.TaskCostScope, 0)
	scopeIndex := make(map[string]int)
	for _, item := range items {
		index, found := scopeIndex[item.WorkspaceID]
		if !found {
			index = len(scopes)
			scopeIndex[item.WorkspaceID] = index
			scopes = append(scopes, billing.TaskCostScope{WorkspaceID: item.WorkspaceID})
		}
		scopes[index].AttemptIDs = append(scopes[index].AttemptIDs, item.ID)
	}
	report, err := billing.ReadTaskCostReportTx(ctx, costreadmodel.NewCostQueries(r.tx), scopes, asOf, 500)
	if errors.Is(err, billing.ErrCostReportLimit) {
		return nil, kernel.ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	byAttempt := make(map[string][]billing.CostReportRow)
	eventIDs := make([]string, 0, len(report.Rows))
	for _, row := range report.Rows {
		eventIDs = append(eventIDs, row.Event.ID)
		attemptID := row.Event.Origin.SourceID
		byAttempt[attemptID] = append(byAttempt[attemptID], row)
	}
	attemptIDs := make([]string, 0, len(items))
	result := make(map[string]monitoring.CallListCosts, len(items))
	for _, item := range items {
		attemptIDs = append(attemptIDs, item.ID)
		costs, err := billing.SummarizeCosts(byAttempt[item.ID])
		if err != nil {
			return nil, err
		}
		result[item.ID] = monitoring.NewCallListCosts(item.BillingUnitID, costs.Totals)
	}
	details := map[string]any{"purpose": purpose, "eventIds": eventIDs, "attemptIds": attemptIDs, "asOf": asOf, "result": "disclosed"}
	if err := r.audit(ctx, r.tx, r.actor, r.actor, "ai_call.list_cost_read", details); err != nil {
		return nil, fmt.Errorf("%w: %w", monitoring.ErrUnavailable, err)
	}
	return result, nil
}

type callAccess struct {
	monitoring.CallFacts
	tx      *sql.Tx
	auth    AdminSnapshotTransactions
	session identity.Session
	actor   string
	audit   TaskReportAudit
}

func (r *callAccess) RelatedTask(ctx context.Context, workspaceID, runID string) (string, error) {
	if err := r.auth.RevalidateAdminTx(ctx, r.tx, r.session, permissions.VideoTaskRead); err != nil {
		if errors.Is(err, kernel.ErrForbidden) {
			return "", nil
		}
		return "", err
	}
	return workflowstore.New(r.tx).FindRunTaskID(ctx, workspaceID, runID)
}

func (r *callAccess) CallCosts(ctx context.Context, attempt ai.SubmittedAttemptSummary, purpose string, cutoff *time.Time, snapshot *monitoring.CostSnapshotRef) (monitoring.CallCosts, error) {
	if r.audit == nil {
		return monitoring.CallCosts{}, monitoring.ErrUnavailable
	}
	if snapshot != nil {
		frozen, err := r.readSnapshotExpense(ctx, attempt.WorkspaceID, purpose, cutoff, *snapshot, "ai_call.cost_read")
		if err != nil {
			return monitoring.CallCosts{}, err
		}
		if frozen.origin.SourceKind != "ai" || frozen.origin.SourceID != attempt.ID {
			return monitoring.CallCosts{}, kernel.ErrNotFound
		}
		return monitoring.CallCosts{BillingUnitID: attempt.BillingUnitID, SnapshotID: frozen.report.ID,
			AsOf: frozen.report.Summary.AsOf, SourceReadAt: frozen.report.Summary.ReadAt,
			Expenses: []monitoring.TaskReportCostEvidence{frozen.evidence}, Totals: []monitoring.TaskReportCostTotal{}}, nil
	}
	asOf, err := r.readCutoff(ctx, cutoff)
	if err != nil {
		return monitoring.CallCosts{}, err
	}
	scopes := []billing.TaskCostScope{{WorkspaceID: attempt.WorkspaceID, AttemptIDs: []string{attempt.ID}}}
	report, err := billing.ReadTaskCostReportTx(ctx, costreadmodel.NewCostQueries(r.tx), scopes, asOf, 100)
	if errors.Is(err, billing.ErrCostReportLimit) {
		return monitoring.CallCosts{}, kernel.ErrInvalid
	}
	if err != nil {
		return monitoring.CallCosts{}, err
	}
	eventIDs := make([]string, 0, len(report.Rows))
	for _, row := range report.Rows {
		eventIDs = append(eventIDs, row.Event.ID)
	}
	details := map[string]any{"purpose": purpose, "workspaceId": attempt.WorkspaceID, "eventIds": eventIDs, "asOf": asOf.UTC(), "result": "disclosed"}
	if err := r.audit(ctx, r.tx, r.actor, attempt.ID, "ai_call.cost_read", details); err != nil {
		return monitoring.CallCosts{}, fmt.Errorf("%w: %w", monitoring.ErrUnavailable, err)
	}
	return monitoring.CallCostsFromBilling(attempt.BillingUnitID, asOf, report), nil
}

func (r *callAccess) PeriodCosts(ctx context.Context, filter monitoring.CostPeriodFilter, selection []monitoring.TaskCreationWindow) (monitoring.CostPeriod, error) {
	if r.audit == nil {
		return monitoring.CostPeriod{}, monitoring.ErrUnavailable
	}
	if filter.Snapshot != nil {
		return r.snapshotPeriodExpense(ctx, filter)
	}
	asOf, err := r.readCutoff(ctx, filter.AsOf)
	if err != nil {
		return monitoring.CostPeriod{}, err
	}
	windows := make([]billing.CostPeriodWindow, 0, len(selection))
	for _, window := range selection {
		windows = append(windows, billing.CostPeriodWindow{From: window.From, Before: window.Before})
	}
	report, err := billing.ReadCostPeriodTx(ctx, costreadmodel.NewCostQueries(r.tx), filter.WorkspaceID, windows, asOf, 500)
	if errors.Is(err, billing.ErrCostReportLimit) {
		return monitoring.CostPeriod{}, kernel.ErrInvalid
	}
	if err != nil {
		return monitoring.CostPeriod{}, err
	}
	attemptIDs, eventIDs := make([]string, 0, len(report.Rows)), make([]string, 0, len(report.Rows))
	for _, row := range report.Rows {
		eventIDs = append(eventIDs, row.Event.ID)
		if row.Event.Origin.SourceKind == "ai" {
			attemptIDs = append(attemptIDs, row.Event.Origin.SourceID)
		}
	}
	models, err := aireadmodel.NewCostQueries(r.tx).AttemptModels(ctx, filter.WorkspaceID, attemptIDs)
	if err != nil {
		return monitoring.CostPeriod{}, err
	}
	permissionErr := r.auth.RevalidateAdminTx(ctx, r.tx, r.session, permissions.AICallRead)
	if permissionErr != nil && !errors.Is(permissionErr, kernel.ErrForbidden) {
		return monitoring.CostPeriod{}, permissionErr
	}
	details := map[string]any{"purpose": filter.Purpose, "workspaceId": filter.WorkspaceID, "eventIds": eventIDs, "asOf": asOf.UTC(),
		"fromDate": filter.FromDate, "beforeDate": filter.BeforeDate, "timeZone": filter.TimeZone, "result": "disclosed"}
	if err := r.audit(ctx, r.tx, r.actor, filter.WorkspaceID, "model_costs.read", details); err != nil {
		return monitoring.CostPeriod{}, fmt.Errorf("%w: %w", monitoring.ErrUnavailable, err)
	}
	return monitoring.CostPeriodFromBilling(asOf.UTC(), report, models, permissionErr == nil), nil
}

type frozenExpense struct {
	report   monitoring.TaskReport
	evidence monitoring.TaskReportCostEvidence
	origin   billing.CostOrigin
}

func (r *callAccess) readSnapshotExpense(ctx context.Context, workspaceID, purpose string, cutoff *time.Time, snapshot monitoring.CostSnapshotRef, action string) (frozenExpense, error) {
	if err := r.auth.RevalidateAdminTx(ctx, r.tx, r.session, permissions.VideoTaskRead); err != nil {
		return frozenExpense{}, err
	}
	report, items, err := monitoringstore.NewTaskReports(r.tx, r.actor).ReadTaskReport(ctx, snapshot.ID, 0, 1)
	if err != nil {
		return frozenExpense{}, err
	}
	if report.Costs == nil || report.WorkspaceID == nil || *report.WorkspaceID != workspaceID ||
		report.Filters == nil || report.Filters.TaskID == nil || len(items) != 1 || items[0].ID != *report.Filters.TaskID {
		return frozenExpense{}, kernel.ErrNotFound
	}
	if cutoff != nil && !cutoff.Equal(report.Summary.AsOf) {
		return frozenExpense{}, kernel.ErrInvalid
	}
	for _, evidence := range items[0].CostEvidence {
		if evidence.EventID != snapshot.EventID {
			continue
		}
		origin, err := costreadmodel.NewCostQueries(r.tx).ReadExpenseIdentity(ctx, workspaceID, snapshot.EventID)
		if err != nil {
			return frozenExpense{}, err
		}
		details := map[string]any{"purpose": purpose, "workspaceId": workspaceID, "snapshotId": report.ID,
			"eventIds": []string{snapshot.EventID}, "asOf": report.Summary.AsOf, "result": "disclosed"}
		if err := r.audit(ctx, r.tx, r.actor, snapshot.EventID, action, details); err != nil {
			return frozenExpense{}, fmt.Errorf("%w: %w", monitoring.ErrUnavailable, err)
		}
		return frozenExpense{report: report, evidence: evidence, origin: origin}, nil
	}
	return frozenExpense{}, kernel.ErrNotFound
}

func (r *callAccess) snapshotPeriodExpense(ctx context.Context, filter monitoring.CostPeriodFilter) (monitoring.CostPeriod, error) {
	frozen, err := r.readSnapshotExpense(ctx, filter.WorkspaceID, filter.Purpose, filter.AsOf, *filter.Snapshot, "model_costs.read")
	if err != nil {
		return monitoring.CostPeriod{}, err
	}
	expense := monitoring.PeriodExpense{Evidence: frozen.evidence, Provider: frozen.origin.Provider}
	if frozen.origin.SourceKind == "ai" {
		models, err := aireadmodel.NewCostQueries(r.tx).AttemptModels(ctx, filter.WorkspaceID, []string{frozen.origin.SourceID})
		if err != nil {
			return monitoring.CostPeriod{}, err
		}
		expense.Model = models[frozen.origin.SourceID]
		if err := r.auth.RevalidateAdminTx(ctx, r.tx, r.session, permissions.AICallRead); err == nil {
			expense.AttemptID = &frozen.origin.SourceID
		} else if !errors.Is(err, kernel.ErrForbidden) {
			return monitoring.CostPeriod{}, err
		}
	}
	return monitoring.CostPeriod{AsOf: frozen.report.Summary.AsOf, SourceReadAt: frozen.report.Summary.ReadAt,
		SnapshotID: frozen.report.ID, Expenses: []monitoring.PeriodExpense{expense}, Totals: []monitoring.TaskReportCostTotal{},
		LinkedCredits: frozen.report.Costs.Credits}, nil
}

func (r *callAccess) readCutoff(ctx context.Context, requested *time.Time) (time.Time, error) {
	var at time.Time
	if err := r.tx.QueryRowContext(ctx, "SELECT transaction_timestamp()").Scan(&at); err != nil {
		return time.Time{}, err
	}
	if requested != nil {
		if requested.IsZero() || requested.After(at) {
			return time.Time{}, kernel.ErrInvalid
		}
		at = *requested
	}
	return at.UTC().Truncate(time.Microsecond), nil
}
