package billing

// ControlFrontierClosure proves an unused downstream charging line was closed
// by a verified disposition of its original preview scope.
type ControlFrontierClosure struct {
	ID, WorkspaceID, UnitID, LineKey, CapabilityCode string
	SourceEventID, TaskID, ScopeID                   string
	Cycle                                            int64
}
