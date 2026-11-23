package workflow

import (
	"context"
	"time"
)

type DAGScope struct {
	WorkspaceID, RunID, ProjectID, TaskID, RequestID, ConfirmationID, UnitID string
	CommandKind, CommandID, CommandRevision, CommandDigest                   string
	ContinuationID                                                           string
	ProjectRevision                                                          int64
	Production                                                               ProductionScope
}
type DAGAnchor struct {
	Result JobResult
	Scope  DAGScope
	Kind   string
}
type DAG struct {
	Scope                                              DAGScope
	ID, RootJobID, RootResultID, PlanDigest, RunStatus string
	RootFence, CurrentCycle, Revision                  int64
	NodeCount, EdgeCount                               int
	CreatedAt                                          time.Time
}
type DAGResultEvent struct {
	WorkspaceID, GraphID, RunID, JobID, ID string
	Cycle                                  int64
}
type DAGRecoveryRequest struct {
	WorkspaceID, GraphID, ActionID, ActorID string
	SourceCycle                             int64
}
type DAGRecoveryReceipt struct {
	DAGRecoveryRequest
	TargetCycle int64
	CreatedAt   time.Time
}
type DAGReuseCandidate struct {
	Scope       DAGScope
	Node        DAGNodeSpec
	JobID       string
	Checkpoint  DAGCheckpoint
	SourceCycle int64
}
type DAGRecoveryChecks struct {
	// Authorize runs before graph locking. Its transaction must hold the current
	// project/authorization gates until commit, including on exact replays.
	Authorize func(context.Context, DAGScope) error
	// AuthorizeNew checks the nodes that need new jobs. Exact replays skip it.
	AuthorizeNew func(context.Context, []DAGNodeSpec) error
	Reusable     func(context.Context, DAGReuseCandidate) (bool, error)
}
type DAGCheckpointOrigin struct {
	Graph DAG
	Cycle int64
	Node  DAGNodeSpec
}

// DAGStore joins the caller's transaction; it has no commit or external I/O.
// Result publishers never lock an existing DAG head. Event consumers lock run
// then graph and read results after commit, without locking running jobs.
type DAGStore interface {
	DBNow(context.Context) (time.Time, error)
	ReadDAGAnchor(context.Context, string, string) (DAGAnchor, error)
	FindDAGByRoot(context.Context, string, string) (DAG, bool, error)
	ReadDAG(context.Context, string, string) (DAG, error)
	LockDAG(context.Context, string, string) (DAG, error)
	InsertDAG(context.Context, DAG) error
	InsertDAGPlan(context.Context, DAG, DAGPlan) error
	InsertDAGCycle(context.Context, DAG, int64, int64, time.Time) error
	InsertDAGJob(context.Context, DAG, int64, DAGNodeSpec, string, time.Time) error
	InsertDAGCycleNode(context.Context, DAG, int64, DAGNodeSpec, DAGNodeFact) error
	ReadDAGPlan(context.Context, string, string) (DAGPlan, error)
	ReadDAGCycleStatus(context.Context, DAG, int64) (string, error)
	ReadDAGNodes(context.Context, DAG, int64) ([]DAGNodeFact, error)
	SetDAGNodeState(context.Context, DAG, int64, string, string) error
	CloseDAGDependency(context.Context, DAG, int64, DAGNodeFact, string, string, time.Time) error
	SetDAGCycleStatus(context.Context, DAG, int64, string) error
	UpdateDAGHead(context.Context, DAG, int64, int64) error
	ReactivateDAGRun(context.Context, DAG) error
	AppendDAGChanged(context.Context, DAG, string, time.Time) error
	ReadDAGResultEvent(context.Context, string, string) (DAGResultEvent, error)
	FindDAGInbox(context.Context, DAGResultEvent) (string, bool, error)
	InsertDAGInbox(context.Context, DAGResultEvent, string, time.Time) error
	FindDAGRecovery(context.Context, DAGRecoveryRequest) (DAGRecoveryReceipt, bool, error)
	InsertDAGRecovery(context.Context, DAGRecoveryReceipt) error
	DAGCheckpointOrigin(context.Context, JobResult) (DAGCheckpointOrigin, error)
	FindDAGCheckpoint(context.Context, string, string) (DAGCheckpoint, bool, error)
	InsertDAGCheckpoint(context.Context, DAGCheckpointOrigin, JobResult, DAGCheckpoint, time.Time) error
}
