package creation

// StageConsumptionOrigin is a metadata-only publication projection for local
// disposition bookkeeping. It cannot carry script content or private input.
type StageConsumptionOrigin struct {
	ID, WorkspaceID, ProjectID, TaskID, RequestID, RunID, JobID, AttemptID, ResultID, Kind string
}
