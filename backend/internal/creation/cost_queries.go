package creation

import "context"

type CostTaskMetadata struct{ ID, RequestID, Kind string }
type CostTaskQueries interface {
	ReadCostTaskMetadata(context.Context, string, []string) ([]CostTaskMetadata, error)
}
