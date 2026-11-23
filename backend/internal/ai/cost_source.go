package ai

import (
	"context"
	"time"
)

// CostSource contains only immutable billing identity, never prompt metadata or
// execution authority. A late external ID does not change the stable request key.
type CostSource struct {
	WorkspaceID, AttemptID, UnitID, Provider, AccountRef, Region, RequestKey, ExternalID string
	OccurredAt                                                                           time.Time
}
type CostReportRun struct{ WorkspaceID, RunID string }

type CostReportAttempt struct {
	CostReportRun
	AttemptID string
}

type CostSourceQueries interface {
	ReadCostSource(context.Context, string, string) (CostSource, bool, error)
}
