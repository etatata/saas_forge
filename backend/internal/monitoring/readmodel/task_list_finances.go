package monitoringreadmodel

import (
	"context"
	"fmt"
	"time"

	costreadmodel "dianying.local/backend/internal/billing/readmodel/costs"
	"dianying.local/backend/internal/monitoring"
)

func (r *taskReader) ReadListFinances(ctx context.Context, tasks []monitoring.TaskSummary, asOf time.Time, purpose string) error {
	if r.authorizeCost == nil || r.audit == nil {
		return monitoring.ErrUnavailable
	}
	if err := r.authorizeCost(ctx); err != nil {
		return err
	}
	if len(tasks) == 0 {
		return nil
	}
	items := make([]monitoring.TaskReportItem, 0, len(tasks))
	taskIDs := make([]string, 0, len(tasks))
	for _, task := range tasks {
		items = append(items, monitoring.TaskReportItem{ID: task.ID, WorkspaceID: task.WorkspaceID})
		taskIDs = append(taskIDs, task.ID)
	}
	source, err := readTaskCostSource(ctx, r.tx, items, asOf, 10000)
	if err != nil {
		return err
	}
	units := make([]costreadmodel.TaskCostUnit, 0, len(source.Runs))
	for _, run := range source.Runs {
		if run.OwnsCredits {
			units = append(units, costreadmodel.TaskCostUnit{WorkspaceID: run.WorkspaceID, UnitID: run.UnitID})
		}
	}
	settlement, err := costreadmodel.NewCostQueries(r.tx).TaskUnitSettlementStates(ctx, units)
	if err != nil {
		return err
	}
	if err := monitoring.SetTaskListFinances(tasks, items, source, settlement, purpose); err != nil {
		return err
	}
	eventIDs := make([]string, 0, len(source.Costs.Rows))
	for _, row := range source.Costs.Rows {
		eventIDs = append(eventIDs, row.Event.ID)
	}
	details := map[string]any{"purpose": purpose, "asOf": asOf, "taskIds": taskIDs, "eventIds": eventIDs, "result": "disclosed"}
	if err := r.audit(ctx, r.tx, r.actor, r.actor, "video_task.list_cost_read", details); err != nil {
		return fmt.Errorf("%w: %w", monitoring.ErrUnavailable, err)
	}
	return nil
}
