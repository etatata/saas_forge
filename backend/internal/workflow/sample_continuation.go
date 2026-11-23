package workflow

import (
	"context"
	"reflect"
	"strconv"
	"time"

	"dianying.local/backend/internal/kernel"
)

const SampleContinuationCommand = "sample_continuation"

type ContinuationFile struct{ FileID, VersionID, SHA256 string }

type ContinuationShot struct {
	NodeKey, JobID, ResultID, OutputID, OutputDigest string
	File                                             ContinuationFile
}

type SampleContinuationSource struct {
	WorkspaceID, ProjectID, TaskID, ReleaseID string
	SampleGraphID, SampleVersionID            string
	SampleJobID, SampleResultID               string
	Sample                                    ContinuationFile
	ProjectRevision, SampleCycle              int64
	DocumentRevision, DocumentDigest          string
	BudgetID, BudgetRevision                  string
	SpecDigest, ProfileDigest, PolicyDigest   string
	Production                                ProductionScope
	Narration                                 []ContinuationFile
	Reused                                    []ContinuationShot
}

type SampleContinuation struct {
	ID, GraphID, PlanDigest, ActorID string
	Source                           SampleContinuationSource
	CreatedAt                        time.Time
}

// TaskCycle preserves the original scope's monotonic task cycle while the
// independently installed suffix graph numbers its own cycles from one.
func (c SampleContinuation) TaskCycle(graphCycle int64) int64 {
	return c.Source.SampleCycle + graphCycle
}

type SampleContinuationStore interface {
	DAGStore
	FindJobResult(context.Context, string, string) (JobResult, bool, error)
	FindSampleContinuationAction(context.Context, string, string, string) (SampleContinuation, bool, error)
	FindSampleContinuationRelease(context.Context, string, string) (SampleContinuation, bool, error)
	InsertSampleContinuation(context.Context, SampleContinuation) error
	InsertSampleContinuationAction(context.Context, string, string, string, string) error
}

// InstallSampleContinuationTx uses an already published sample result as the
// anchor. Only this path installs a DAG without a live root lease. The caller
// has authorized the original merchant, budget, files and current document.
func InstallSampleContinuationTx(ctx context.Context, s SampleContinuationStore, actor, action string, in SampleContinuationSource, plan DAGPlan, authorizeNew func() error) (SampleContinuation, error) {
	var empty SampleContinuation
	if s == nil || authorizeNew == nil || !runUUID.MatchString(actor) || !runUUID.MatchString(action) || !in.valid() {
		return empty, kernel.ErrInvalid
	}
	p, digest, err := NormalizeDAGPlan(plan)
	if err != nil {
		return empty, err
	}
	if !in.admitsRemainder(p) {
		return empty, kernel.ErrConflict
	}
	graph, err := s.LockDAG(ctx, in.WorkspaceID, in.SampleGraphID)
	if err != nil {
		return empty, err
	}
	scope := graph.Scope
	if scope.ProjectID != in.ProjectID || scope.TaskID != in.TaskID || scope.CommandID != in.ReleaseID ||
		scope.CommandKind != "storyboard_production" || scope.ProjectRevision != in.ProjectRevision || scope.CommandRevision != in.DocumentRevision ||
		scope.CommandDigest != in.DocumentDigest || graph.CurrentCycle != in.SampleCycle || scope.Production != in.Production {
		return empty, kernel.ErrConflict
	}
	checkSame := func(old SampleContinuation) error {
		if old.PlanDigest != digest || !reflect.DeepEqual(old.Source, in) {
			return kernel.ErrConflict
		}
		return nil
	}
	if old, found, err := s.FindSampleContinuationAction(ctx, in.WorkspaceID, actor, action); err != nil {
		return empty, err
	} else if found {
		return old, checkSame(old)
	}
	if old, found, err := s.FindSampleContinuationRelease(ctx, in.WorkspaceID, in.ReleaseID); err != nil {
		return empty, err
	} else if found {
		if err := checkSame(old); err != nil {
			return empty, err
		}
		return old, s.InsertSampleContinuationAction(ctx, in.WorkspaceID, actor, action, old.ID)
	}
	if graph.RunStatus != "running" && graph.RunStatus != "queued" {
		return empty, kernel.ErrConflict
	}
	if err := authorizeNew(); err != nil {
		return empty, err
	}
	if err := requireSampleContinuationCheckpoints(ctx, s, graph, in); err != nil {
		return empty, err
	}
	result, found, err := s.FindJobResult(ctx, in.WorkspaceID, in.SampleJobID)
	if err != nil {
		return empty, err
	}
	if !found || result.ID != in.SampleResultID || result.Status != "succeeded" || result.RunID != scope.RunID {
		return empty, kernel.ErrConflict
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return empty, err
	}
	receipt := SampleContinuation{ID: kernel.NewID(), GraphID: kernel.NewID(), PlanDigest: digest, ActorID: actor, Source: in, CreatedAt: at}
	if err := s.InsertSampleContinuation(ctx, receipt); err != nil {
		return empty, err
	}
	scope.ContinuationID, scope.CommandKind, scope.CommandID = receipt.ID, SampleContinuationCommand, receipt.ID
	remaining := DAG{Scope: scope, ID: receipt.GraphID, RootJobID: result.JobID, RootResultID: result.ID, RootFence: result.Fence,
		PlanDigest: digest, NodeCount: len(p.Nodes), CurrentCycle: 1, Revision: 1, CreatedAt: at}
	if _, err := installDAG(ctx, s, remaining, p, at); err != nil {
		return empty, err
	}
	if err := s.InsertSampleContinuationAction(ctx, in.WorkspaceID, actor, action, receipt.ID); err != nil {
		return empty, err
	}
	return receipt, nil
}

func requireSampleContinuationCheckpoints(ctx context.Context, s DAGStore, graph DAG, in SampleContinuationSource) error {
	nodes, err := s.ReadDAGNodes(ctx, graph, in.SampleCycle)
	if err != nil {
		return err
	}
	byKey := make(map[string]DAGNodeFact, len(nodes))
	for _, n := range nodes {
		byKey[n.Key] = n
	}
	matches := func(n DAGNodeFact, job, result, digest string) bool {
		return n.JobState == "succeeded" && n.JobID == job && n.ResultID == result &&
			n.Checkpoint != nil && n.Checkpoint.ResultID == result && n.Checkpoint.OutputDigest == digest
	}
	if !matches(byKey[SampleComposeNode], in.SampleJobID, in.SampleResultID, in.Sample.SHA256) {
		return kernel.ErrConflict
	}
	for _, shot := range in.Reused {
		if !matches(byKey[shot.NodeKey], shot.JobID, shot.ResultID, shot.OutputDigest) {
			return kernel.ErrConflict
		}
	}
	return nil
}

func (in SampleContinuationSource) valid() bool {
	for _, id := range []string{in.WorkspaceID, in.ProjectID, in.TaskID, in.ReleaseID, in.SampleGraphID,
		in.SampleVersionID, in.SampleJobID, in.SampleResultID, in.Production.UnitID, in.BudgetID} {
		if !runUUID.MatchString(id) {
			return false
		}
	}
	if !in.Production.valid(in.Production.UnitID) || !in.Production.IsSample() || in.ProjectRevision < 0 || in.SampleCycle < 1 ||
		in.DocumentRevision == "" || !dagDigest.MatchString(in.DocumentDigest) || !dagDigest.MatchString(in.SpecDigest) ||
		in.ProfileDigest != "" && !dagDigest.MatchString(in.ProfileDigest) || !dagDigest.MatchString(in.PolicyDigest) || in.BudgetRevision == "" || !in.Sample.valid() ||
		len(in.Reused) != in.Production.FirstShotCount || len(in.Reused) > 1024 || len(in.Narration) > 400 {
		return false
	}
	for i, shot := range in.Reused {
		if shot.NodeKey != "video_"+strconv.Itoa(i) || !runUUID.MatchString(shot.JobID) || !runUUID.MatchString(shot.ResultID) ||
			!runUUID.MatchString(shot.OutputID) || !dagDigest.MatchString(shot.OutputDigest) || !shot.File.valid() {
			return false
		}
	}
	for _, file := range in.Narration {
		if !file.valid() {
			return false
		}
	}
	return true
}

func (f ContinuationFile) valid() bool {
	return runUUID.MatchString(f.FileID) && runUUID.MatchString(f.VersionID) && dagDigest.MatchString(f.SHA256)
}

func (in SampleContinuationSource) admitsRemainder(p DAGPlan) bool {
	if len(p.Nodes) < 2 || len(p.Nodes)+in.Production.FirstShotCount > 1024 {
		return false
	}
	keys := make(map[string]bool, len(p.Nodes)-1)
	for i := range len(p.Nodes) - 1 {
		keys["video_"+strconv.Itoa(in.Production.FirstShotCount+i)] = true
	}
	compose := false
	for _, node := range p.Nodes {
		if node.Key == "compose" {
			if node.Kind != "compose" || len(node.Parents) != len(keys) {
				return false
			}
			for _, parent := range node.Parents {
				if !keys[parent] {
					return false
				}
			}
			compose = true
		} else if node.Kind != "video" || len(node.Parents) != 0 || !keys[node.Key] {
			return false
		}
	}
	return compose
}
