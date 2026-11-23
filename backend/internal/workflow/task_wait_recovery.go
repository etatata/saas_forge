package workflow

import (
	"context"
	"encoding/json"
	"reflect"
	"time"

	"dianying.local/backend/internal/kernel"
)

const (
	TaskWaitRecoveryKind     = "wait_recovery"
	TaskWaitRecoveryKeyframe = "wait_recovery_keyframe"
	TaskWaitRecoveryVideo    = "wait_recovery_video"
	TaskWaitRecoveryCompose  = "wait_recovery_compose"
)

type TaskWaitRecoveryReceipt struct {
	WorkspaceID, ProjectID, TaskID, ExpiryEventID string
	UnitID, ConfirmationID, RunID, RootJobID      string
	ActorID, ActionDigest                         string
	CreatedAt                                     time.Time
}

type TaskWaitRecoveryCommand struct {
	TaskWaitRecoveryReceipt
	QuoteScope json.RawMessage
}

type TaskWaitRecoveryJob struct {
	Command                    TaskWaitRecoveryCommand
	GraphID, NodeKey, NodeKind string
}
type TaskWaitDemandNode struct {
	NodeKey string `json:"nodeKey"`
	ItemKey string `json:"itemKey"`
}
type TaskWaitRecoveryDemand struct {
	LineKey  string               `json:"lineKey"`
	Quantity string               `json:"quantity"`
	Nodes    []TaskWaitDemandNode `json:"nodes"`
}
type TaskWaitRecoveryTerms struct {
	ExpiryEventID           string                      `json:"expiryEventId"`
	VideoTaskID             string                      `json:"videoTaskId"`
	OriginalScopeID         string                      `json:"originalScopeId"`
	OriginalCycle           int64                       `json:"originalCycle"`
	Source                  TaskWaitRecoverySource      `json:"source"`
	Demand                  TaskWaitRecoveryDemand      `json:"demand"`
	Storyboard              *TaskWaitRecoveryProduction `json:"storyboard,omitempty"`
	Continuation            string                      `json:"continuation,omitempty"`
	RegenerationFallback    bool                        `json:"regenerationFallback,omitempty"`
	ReleasedPreviewRevision int64                       `json:"releasedPreviewRevision,omitempty"`
}

type TaskWaitRecoveryLink struct {
	Command TaskWaitRecoveryCommand
	Terms   TaskWaitRecoveryTerms
}

// TaskWaitRecoveryProduction freezes a confirmed storyboard and the pending
// production plan when a storyboard or sample wait expires.
type TaskWaitRecoveryProduction struct {
	Revision      string                    `json:"revision"`
	Digest        string                    `json:"digest"`
	Snapshot      json.RawMessage           `json:"snapshot"`
	Production    *ProductionScope          `json:"production,omitempty"`
	Plan          DAGPlan                   `json:"plan"`
	CompilerRunID string                    `json:"compilerRunId,omitempty"`
	Sample        *SampleContinuationSource `json:"sample,omitempty"`
}

func (t TaskWaitRecoveryTerms) IsProduction() bool {
	return t.Storyboard != nil || t.Source.CommandKind == "storyboard_production" || t.Continuation == "production"
}

func (c TaskWaitRecoveryCommand) Terms() (TaskWaitRecoveryTerms, error) {
	var terms TaskWaitRecoveryTerms
	if json.Unmarshal(c.QuoteScope, &terms) != nil || terms.ExpiryEventID != c.ExpiryEventID || terms.VideoTaskID != c.TaskID ||
		terms.OriginalCycle < 0 || terms.Source.Cycle < 1 ||
		!runUUID.MatchString(terms.Source.GraphID) || len(terms.Demand.Nodes) == 0 {
		return TaskWaitRecoveryTerms{}, kernel.ErrConflict
	}
	if terms.Source.CommandKind == SampleContinuationCommand {
		doc := terms.Storyboard
		if doc == nil || doc.Sample == nil || !runUUID.MatchString(terms.OriginalScopeID) || terms.OriginalScopeID == terms.Source.RootJobID ||
			terms.OriginalCycle <= doc.Sample.SampleCycle || terms.OriginalCycle-doc.Sample.SampleCycle != terms.Source.Cycle {
			return TaskWaitRecoveryTerms{}, kernel.ErrConflict
		}
	} else if terms.ReleasedPreviewRevision != 0 {
		if terms.ReleasedPreviewRevision < 1 || terms.RegenerationFallback || terms.Storyboard == nil || terms.Continuation != "" ||
			!runUUID.MatchString(terms.OriginalScopeID) || terms.Source.CommandKind != MarketingRegenerationKind ||
			(terms.OriginalScopeID == terms.Source.RootJobID && terms.OriginalCycle != terms.Source.Cycle) {
			return TaskWaitRecoveryTerms{}, kernel.ErrConflict
		}
	} else if terms.RegenerationFallback {
		if terms.Storyboard == nil || terms.Continuation != "" || !runUUID.MatchString(terms.OriginalScopeID) ||
			terms.OriginalScopeID == terms.Source.RootJobID ||
			(terms.Source.CommandKind != "stage_start" && terms.Source.CommandKind != MarketingRegenerationKind) {
			return TaskWaitRecoveryTerms{}, kernel.ErrConflict
		}
	} else if terms.OriginalScopeID != terms.Source.RootJobID || terms.OriginalCycle != terms.Source.Cycle {
		return TaskWaitRecoveryTerms{}, kernel.ErrConflict
	}
	if terms.Continuation == "" {
		if terms.Source.CommandKind == TaskWaitRecoveryKind && terms.Storyboard == nil {
			return TaskWaitRecoveryTerms{}, kernel.ErrConflict
		}
	} else if (terms.Continuation != "preview" && terms.Continuation != "production") || terms.Source.CommandKind != TaskWaitRecoveryKind || terms.Storyboard != nil {
		return TaskWaitRecoveryTerms{}, kernel.ErrConflict
	}
	if storyboard := terms.Storyboard; storyboard != nil {
		if storyboard.Revision == "" || !dagDigest.MatchString(storyboard.Digest) || !json.Valid(storyboard.Snapshot) ||
			(storyboard.Sample != nil) != (storyboard.Production != nil && storyboard.Production.IsSample()) {
			return TaskWaitRecoveryTerms{}, kernel.ErrConflict
		}
		if sample := storyboard.Sample; sample != nil && (sample.WorkspaceID != c.WorkspaceID || sample.ProjectID != c.ProjectID || sample.TaskID != c.TaskID || sample.Production.UnitID == c.UnitID) {
			return TaskWaitRecoveryTerms{}, kernel.ErrConflict
		}
		if _, _, err := projectTaskWaitRecoveryDAG(DAGPlan{}, terms); err != nil {
			return TaskWaitRecoveryTerms{}, err
		}
	}
	return terms, nil
}

type TaskWaitRecoverySource struct {
	RunID           string                 `json:"runId"`
	RootJobID       string                 `json:"rootJobId"`
	RootResultID    string                 `json:"rootResultId"`
	GraphID         string                 `json:"graphId"`
	CommandID       string                 `json:"commandId"`
	CommandKind     string                 `json:"commandKind"`
	CommandRevision string                 `json:"commandRevision"`
	CommandDigest   string                 `json:"commandDigest"`
	PlanDigest      string                 `json:"planDigest"`
	Cycle           int64                  `json:"cycle"`
	Nodes           []TaskWaitRecoveryNode `json:"nodes"`
}

type TaskWaitRecoveryNode struct {
	Key        string         `json:"key"`
	JobID      string         `json:"jobId"`
	ResultID   string         `json:"resultId,omitempty"`
	State      string         `json:"state"`
	Checkpoint *DAGCheckpoint `json:"checkpoint,omitempty"`
}

// FreezeTaskWaitRecoverySource seals the exact terminal graph returned by the
// workflow store while the project and graph are locked by the caller.
func FreezeTaskWaitRecoverySource(f ExecutionOutcome, cycle int64) (TaskWaitRecoverySource, error) {
	var out TaskWaitRecoverySource
	g := f.Graph
	if g == nil || cycle < 1 || g.Scope.RunID != f.Run.ID || f.RootStatus != "succeeded" {
		return out, kernel.ErrConflict
	}
	root := f.Run.JobID
	if c := f.SampleContinuation; c != nil {
		if c.GraphID != g.ID || c.ID != g.Scope.ContinuationID || c.Source.SampleResultID != g.RootResultID || c.TaskCycle(g.CurrentCycle) != cycle {
			return out, kernel.ErrConflict
		}
		root, cycle = c.Source.SampleJobID, g.CurrentCycle
	}
	if g.RootJobID != root || g.CurrentCycle != cycle {
		return out, kernel.ErrConflict
	}
	switch f.Evaluation.Status {
	case "succeeded", "failed", "canceled":
	default:
		return out, kernel.ErrConflict
	}
	plan, digest, err := NormalizeDAGPlan(f.Plan)
	if err != nil || digest != g.PlanDigest || len(plan.Nodes) != g.NodeCount || len(f.Nodes) != g.NodeCount {
		return out, kernel.ErrConflict
	}
	facts := make(map[string]DAGNodeFact, len(f.Nodes))
	for _, node := range f.Nodes {
		facts[node.Key] = node
	}
	nodes := make([]TaskWaitRecoveryNode, 0, len(plan.Nodes))
	for _, spec := range plan.Nodes {
		fact := facts[spec.Key]
		state := f.Evaluation.States[spec.Key]
		if state != fact.JobState || !runUUID.MatchString(fact.JobID) {
			return out, kernel.ErrConflict
		}
		node := TaskWaitRecoveryNode{Key: spec.Key, JobID: fact.JobID, ResultID: fact.ResultID, State: state}
		if state == "succeeded" {
			checkpoint := fact.Checkpoint
			if checkpoint == nil || checkpoint.ResultID != fact.ResultID || !runUUID.MatchString(checkpoint.ResultID) ||
				checkpoint.InputDigest != spec.InputDigest || checkpoint.SpecDigest != spec.SpecDigest || !dagDigest.MatchString(checkpoint.OutputDigest) {
				return out, kernel.ErrConflict
			}
			for _, parent := range spec.Parents {
				if f.Evaluation.States[parent] != "succeeded" {
					return out, kernel.ErrConflict
				}
			}
			copy := *checkpoint
			node.Checkpoint = &copy
		}
		nodes = append(nodes, node)
	}
	return TaskWaitRecoverySource{RunID: f.Run.ID, RootJobID: g.RootJobID, RootResultID: g.RootResultID, GraphID: g.ID,
		CommandID: g.Scope.CommandID, CommandKind: g.Scope.CommandKind, CommandRevision: g.Scope.CommandRevision,
		CommandDigest: g.Scope.CommandDigest, PlanDigest: g.PlanDigest, Cycle: cycle, Nodes: nodes}, nil
}

type TaskWaitRecoveryDAGStore interface {
	DAGStore
	ReadTaskWaitRecoveryCommand(context.Context, string, string, string) (TaskWaitRecoveryCommand, error)
}

// InstallTaskWaitRecoveryDAGTx only publishes the unfinished subset approved in
// the independently funded command. The original successful results stay in
// their original graph and are read through the frozen command.
func InstallTaskWaitRecoveryDAGTx(ctx context.Context, s TaskWaitRecoveryDAGStore, r JobResult) (DAG, error) {
	if s == nil || !runUUID.MatchString(r.WorkspaceID) || !runUUID.MatchString(r.ID) || r.Status != "succeeded" {
		return DAG{}, kernel.ErrInvalid
	}
	anchor, err := s.ReadDAGAnchor(ctx, r.WorkspaceID, r.ID)
	if err != nil {
		return DAG{}, err
	}
	if anchor.Result != r || anchor.Kind != TaskWaitRecoveryKind {
		return DAG{}, kernel.ErrConflict
	}
	command, err := s.ReadTaskWaitRecoveryCommand(ctx, r.WorkspaceID, r.RunID, r.JobID)
	if err != nil {
		return DAG{}, err
	}
	terms, err := command.Terms()
	if err != nil {
		return DAG{}, err
	}
	old, err := s.ReadDAG(ctx, r.WorkspaceID, terms.Source.GraphID)
	if err != nil {
		return DAG{}, err
	}
	if old.Scope.TaskID != r.VideoTaskID || old.Scope.RequestID != r.RequestID || old.Scope.ProjectID != anchor.Scope.ProjectID ||
		old.Scope.RunID == r.RunID || old.Scope.UnitID == anchor.Scope.UnitID {
		return DAG{}, kernel.ErrConflict
	}
	plan, err := readDAGPlan(ctx, s, old)
	if err != nil {
		return DAG{}, err
	}
	nodes, err := s.ReadDAGNodes(ctx, old, terms.Source.Cycle)
	if err != nil {
		return DAG{}, err
	}
	evaluation, err := EvaluateDAG(plan, nodes)
	if err != nil {
		return DAG{}, err
	}
	actual, err := FreezeTaskWaitRecoverySource(ExecutionOutcome{Run: Run{ID: old.Scope.RunID, JobID: old.RootJobID}, RootStatus: "succeeded", Graph: &old, Plan: plan, Nodes: nodes, Evaluation: evaluation}, terms.Source.Cycle)
	if err != nil || !reflect.DeepEqual(actual, terms.Source) {
		return DAG{}, kernel.ErrConflict
	}
	if doc := terms.Storyboard; doc != nil && doc.Sample != nil {
		sampleGraph := old
		if terms.Source.CommandKind == SampleContinuationCommand {
			sampleGraph, err = s.ReadDAG(ctx, r.WorkspaceID, doc.Sample.SampleGraphID)
			if err != nil {
				return DAG{}, err
			}
			if sampleGraph.RootJobID != terms.OriginalScopeID || sampleGraph.Scope.CommandID != doc.Sample.ReleaseID || sampleGraph.Scope.RunID != old.Scope.RunID || sampleGraph.CurrentCycle != doc.Sample.SampleCycle {
				return DAG{}, kernel.ErrConflict
			}
		}
		if err := requireSampleContinuationCheckpoints(ctx, s, sampleGraph, *doc.Sample); err != nil {
			return DAG{}, err
		}
	}
	plan, digest, err := projectTaskWaitRecoveryDAG(plan, terms)
	if err != nil {
		return DAG{}, err
	}
	if previous, found, err := s.FindDAGByRoot(ctx, r.WorkspaceID, r.JobID); err != nil {
		return DAG{}, err
	} else if found {
		if previous.RootResultID != r.ID || previous.RootFence != r.Fence || previous.PlanDigest != digest {
			return DAG{}, kernel.ErrConflict
		}
		return previous, nil
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return DAG{}, err
	}
	graph := DAG{Scope: anchor.Scope, ID: kernel.NewID(), RootJobID: r.JobID, RootResultID: r.ID, RootFence: r.Fence, PlanDigest: digest, NodeCount: len(plan.Nodes), CurrentCycle: 1, Revision: 1, CreatedAt: at}
	return installDAG(ctx, s, graph, plan, at)
}

func projectTaskWaitRecoveryDAG(plan DAGPlan, terms TaskWaitRecoveryTerms) (DAGPlan, string, error) {
	native, recovery := "keyframe", TaskWaitRecoveryKeyframe
	if terms.IsProduction() {
		native, recovery = "video", TaskWaitRecoveryVideo
	} else if terms.Source.CommandKind != "stage_start" && terms.Continuation != "preview" {
		return DAGPlan{}, "", kernel.ErrConflict
	}
	demand := make(map[string]bool, len(terms.Demand.Nodes))
	items := make(map[string]bool, len(demand))
	for _, node := range terms.Demand.Nodes {
		if node.ItemKey == "" || demand[node.NodeKey] || items[node.ItemKey] {
			return DAGPlan{}, "", kernel.ErrConflict
		}
		demand[node.NodeKey], items[node.ItemKey] = true, true
	}
	success := make(map[string]bool, len(terms.Source.Nodes))
	continuedSample := terms.Source.CommandKind == SampleContinuationCommand
	if terms.Storyboard != nil {
		compilerRun := terms.Storyboard.CompilerRunID
		fromSeparateCompiler := runUUID.MatchString(compilerRun) && compilerRun != terms.Source.RunID
		originValid := false
		switch terms.Source.CommandKind {
		case "stage_start":
			originValid = compilerRun == ""
		case MarketingRegenerationKind:
			originValid = terms.ReleasedPreviewRevision != 0 && fromSeparateCompiler ||
				terms.ReleasedPreviewRevision == 0 && compilerRun == ""
		case TaskWaitRecoveryKind:
			originValid = fromSeparateCompiler
		}
		if sample := terms.Storyboard.Sample; sample != nil {
			originValid = sampleRecoveryOrigin(terms, *sample)
		}
		if !originValid || len(terms.Source.Nodes) == 0 {
			return DAGPlan{}, "", kernel.ErrConflict
		}
		for _, node := range terms.Source.Nodes {
			if continuedSample {
				success[node.Key] = node.State == "succeeded"
			} else if node.State != "succeeded" {
				return DAGPlan{}, "", kernel.ErrConflict
			}
		}
		plan = terms.Storyboard.Plan
		if !continuedSample && len(plan.Nodes) != len(demand)+1 {
			return DAGPlan{}, "", kernel.ErrConflict
		}
	} else {
		for _, node := range terms.Source.Nodes {
			success[node.Key] = node.State == "succeeded"
		}
	}
	var selected DAGPlan
	for _, node := range plan.Nodes {
		if success[node.Key] {
			continue
		}
		if terms.Continuation != "" {
			switch node.Kind {
			case recovery:
				node.Kind = native
			case TaskWaitRecoveryCompose:
				node.Kind = "compose"
			default:
				return DAGPlan{}, "", kernel.ErrConflict
			}
		}
		switch {
		case node.Kind == native && demand[node.Key]:
			if terms.Storyboard != nil && len(node.Parents) != 0 {
				return DAGPlan{}, "", kernel.ErrConflict
			}
			node.Kind = recovery
			delete(demand, node.Key)
		case native == "video" && node.Kind == "compose":
			if terms.Storyboard != nil && !continuedSample && (node.Key != "compose" || len(node.Parents) != len(terms.Demand.Nodes)) {
				return DAGPlan{}, "", kernel.ErrConflict
			}
			node.Kind = TaskWaitRecoveryCompose
		default:
			return DAGPlan{}, "", kernel.ErrConflict
		}
		parents := make([]string, 0, len(node.Parents))
		for _, parent := range node.Parents {
			if !success[parent] {
				parents = append(parents, parent)
			}
		}
		node.Parents = parents
		selected.Nodes = append(selected.Nodes, node)
	}
	if len(demand) != 0 {
		return DAGPlan{}, "", kernel.ErrConflict
	}
	return NormalizeDAGPlan(selected)
}

func sampleRecoveryOrigin(terms TaskWaitRecoveryTerms, sample SampleContinuationSource) bool {
	doc, source := terms.Storyboard, terms.Source
	if !sample.valid() || doc.Production == nil || *doc.Production != sample.Production || doc.CompilerRunID != "" ||
		doc.Revision != sample.DocumentRevision || doc.Digest != sample.DocumentDigest || source.CommandRevision != doc.Revision || source.CommandDigest != doc.Digest ||
		!sample.admitsRemainder(doc.Plan) {
		return false
	}
	if source.CommandKind == SampleContinuationCommand {
		_, digest, err := NormalizeDAGPlan(doc.Plan)
		return err == nil && digest == source.PlanDigest && source.GraphID != sample.SampleGraphID && source.RootJobID == sample.SampleJobID && source.RootResultID == sample.SampleResultID
	}
	if source.CommandKind != "storyboard_production" || source.CommandID != sample.ReleaseID || source.GraphID != sample.SampleGraphID || source.Cycle != sample.SampleCycle {
		return false
	}
	for _, node := range source.Nodes {
		if node.Key == SampleComposeNode {
			return node.JobID == sample.SampleJobID && node.ResultID == sample.SampleResultID && node.Checkpoint != nil && node.Checkpoint.OutputDigest == sample.Sample.SHA256
		}
	}
	return false
}
