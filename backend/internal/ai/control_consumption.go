package ai

import "time"

// Origins are immutable execution metadata. They contain neither request bodies
// nor authority to submit, query, publish, or charge.
type ExecutionControlOrigin struct {
	Attempt                                          Attempt
	ProjectID, TaskID, RequestID, Reference, ItemKey string
}
type ExecutionControlClosure struct {
	Origin   ExecutionControlOrigin
	ID, Kind string
	At       time.Time
}
type ExecutionControlConsumption struct {
	WorkspaceID, AttemptID, EventID, Consumer, UnitID, LineKey, EffectID string
}
