package billing

// A repair stage spends a bounded responsibility authorization, never a second
// billable quantity. Native execution and child task identity are separate.
type PlatformRepairStageAuthorization struct {
	ID, WorkspaceID, RequestID, SourceTaskID, SourceOutputID, OriginalActionID            string
	CapabilityCode, UnitID, LineKey, LogicalUnitID, RepairScopeID, Quantity, SourceDigest string
}
