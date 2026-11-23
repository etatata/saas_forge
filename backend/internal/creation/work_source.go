package creation

// TaskWorkSource is body-free task provenance. Consumers still validate their
// current authorization and confirmed execution scope in the same transaction.
type TaskWorkSource struct{ ProjectID, RequestID, TaskID, Kind, VariantKey, Status string }
