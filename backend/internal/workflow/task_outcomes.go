package workflow

// ExecutionOutcome is a current source-domain read, not a cached monitoring
// status. Root completion and complete DAG scope are intentionally separate.
type ExecutionOutcome struct {
	Run                                Run
	CommandKind, CommandID, RootStatus string
	RootFence                          int64
	Graph                              *DAG
	Plan                               DAGPlan
	Nodes                              []DAGNodeFact
	Evaluation                         DAGEvaluation
	SampleContinuation                 *SampleContinuation
}

func (f ExecutionOutcome) TaskCycle() int64 {
	if f.Graph == nil {
		return 0
	}
	if f.SampleContinuation != nil {
		return f.SampleContinuation.TaskCycle(f.Graph.CurrentCycle)
	}
	return f.Graph.CurrentCycle
}

type TaskOutcomeSource struct {
	TaskID, RootJobID, GraphID string
	RootKind                   string
	Cycle                      int64
}
