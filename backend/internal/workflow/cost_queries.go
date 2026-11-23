package workflow

import "context"

type CostTarget struct{ UnitID, TaskID string }

type CostReportTask struct{ WorkspaceID, TaskID string }
type CostReportRun struct {
	CostReportTask
	RunID, UnitID string
	OwnsCredits   bool
}

type CostTargetQueries interface {
	ReadBillingCostTasks(context.Context, string, string) ([]string, error)
	ReadCostTargets(context.Context, string, []CostTarget) ([]CostTarget, error)
}
