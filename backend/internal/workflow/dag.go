package workflow

import (
	"context"
	"math"
	"time"

	"dianying.local/backend/internal/kernel"
)

// RequireDAGReceiptTx verifies a replay skipped publishing only because the
// exact original scope was already committed, never backfilling generic results.
func RequireDAGReceiptTx(ctx context.Context, s DAGStore, r JobResult, p DAGPlan) (DAG, error) {
	_, digest, err := NormalizeDAGPlan(p)
	if err != nil {
		return DAG{}, err
	}
	if s == nil || !runUUID.MatchString(r.WorkspaceID) || !runUUID.MatchString(r.JobID) || !runUUID.MatchString(r.ID) {
		return DAG{}, kernel.ErrInvalid
	}
	g, found, err := s.FindDAGByRoot(ctx, r.WorkspaceID, r.JobID)
	if err != nil {
		return DAG{}, err
	}
	if !found || g.RootResultID != r.ID || g.RootFence != r.Fence || g.PlanDigest != digest {
		return DAG{}, kernel.ErrConflict
	}
	return g, nil
}

func InstallDAGTx(ctx context.Context, s DAGStore, r JobResult, in DAGPlan) (DAG, error) {
	p, digest, err := NormalizeDAGPlan(in)
	if err != nil {
		return DAG{}, err
	}
	if s == nil || !runUUID.MatchString(r.WorkspaceID) || !runUUID.MatchString(r.ID) || r.Status != "succeeded" {
		return DAG{}, kernel.ErrInvalid
	}
	a, err := s.ReadDAGAnchor(ctx, r.WorkspaceID, r.ID)
	if err != nil {
		return DAG{}, err
	}
	if a.Result != r || a.Kind != "stage_start" && a.Kind != "storyboard_production" && a.Kind != MarketingRegenerationKind {
		return DAG{}, kernel.ErrConflict
	}
	if !a.Scope.Production.admitsDAG(p) {
		return DAG{}, kernel.ErrConflict
	}
	if old, found, err := s.FindDAGByRoot(ctx, r.WorkspaceID, r.JobID); err != nil {
		return DAG{}, err
	} else if found {
		if old.RootResultID != r.ID || old.PlanDigest != digest {
			return DAG{}, kernel.ErrConflict
		}
		return old, nil
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return DAG{}, err
	}
	g := DAG{Scope: a.Scope, ID: kernel.NewID(), RootJobID: r.JobID, RootResultID: r.ID, RootFence: r.Fence, PlanDigest: digest, NodeCount: len(p.Nodes), CurrentCycle: 1, Revision: 1, CreatedAt: at}
	return installDAG(ctx, s, g, p, at)
}

func installDAG(ctx context.Context, s DAGStore, g DAG, p DAGPlan, at time.Time) (DAG, error) {
	for _, n := range p.Nodes {
		g.EdgeCount += len(n.Parents)
	}
	if err := s.InsertDAG(ctx, g); err != nil {
		return DAG{}, err
	}
	if err := s.InsertDAGPlan(ctx, g, p); err != nil {
		return DAG{}, err
	}
	if err := s.InsertDAGCycle(ctx, g, 1, 0, at); err != nil {
		return DAG{}, err
	}
	for _, n := range p.Nodes {
		f := DAGNodeFact{Key: n.Key, JobID: kernel.NewID(), State: "blocked"}
		if len(n.Parents) == 0 {
			f.State = "ready"
		}
		if err := s.InsertDAGJob(ctx, g, 1, n, f.JobID, at); err != nil {
			return DAG{}, err
		}
		if err := s.InsertDAGCycleNode(ctx, g, 1, n, f); err != nil {
			return DAG{}, err
		}
	}
	if err := s.AppendDAGChanged(ctx, g, "cycle_ready", at); err != nil {
		return DAG{}, err
	}
	return g, nil
}
func readDAGPlan(ctx context.Context, s DAGStore, g DAG) (DAGPlan, error) {
	p, err := s.ReadDAGPlan(ctx, g.Scope.WorkspaceID, g.ID)
	if err != nil {
		return DAGPlan{}, err
	}
	p, digest, err := NormalizeDAGPlan(p)
	if err != nil {
		return DAGPlan{}, err
	}
	if digest != g.PlanDigest || len(p.Nodes) != g.NodeCount {
		return DAGPlan{}, kernel.ErrConflict
	}
	return p, nil
}

// ReconcileDAGTx is the durable sweep path. It does not require an event to have
// arrived, and does not overwrite any other consumer's outbox progress.
func ReconcileDAGTx(ctx context.Context, s DAGStore, wid, id string) (DAG, error) {
	if s == nil || !runUUID.MatchString(wid) || !runUUID.MatchString(id) {
		return DAG{}, kernel.ErrInvalid
	}
	g, err := s.LockDAG(ctx, wid, id)
	if err != nil {
		return DAG{}, err
	}
	return reconcileDAG(ctx, s, g)
}
func reconcileDAG(ctx context.Context, s DAGStore, g DAG) (DAG, error) {
	p, err := readDAGPlan(ctx, s, g)
	if err != nil {
		return DAG{}, err
	}
	facts, err := s.ReadDAGNodes(ctx, g, g.CurrentCycle)
	if err != nil {
		return DAG{}, err
	}
	evaluation, err := EvaluateDAG(p, facts)
	if err != nil {
		return DAG{}, err
	}
	oldStatus, err := s.ReadDAGCycleStatus(ctx, g, g.CurrentCycle)
	if err != nil {
		return DAG{}, err
	}
	byKey := map[string]DAGNodeFact{}
	failures := map[string]DAGDependencyFailure{}
	for _, f := range facts {
		byKey[f.Key] = f
	}
	for _, f := range evaluation.Failures {
		failures[f.Key] = f
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return DAG{}, err
	}
	changed := false
	order, _ := dagOrder(p)
	for _, key := range order {
		state := evaluation.States[key]
		f := byKey[key]
		if failure, ok := failures[key]; ok {
			if err := s.CloseDAGDependency(ctx, g, g.CurrentCycle, f, failure.Upstream, evaluation.States[failure.Upstream], at); err != nil {
				return DAG{}, err
			}
		}
		if f.State != state {
			if err := s.SetDAGNodeState(ctx, g, g.CurrentCycle, key, state); err != nil {
				return DAG{}, err
			}
			changed = true
		}
	}
	if oldStatus != evaluation.Status {
		if err := s.SetDAGCycleStatus(ctx, g, g.CurrentCycle, evaluation.Status); err != nil {
			return DAG{}, err
		}
		changed = true
	}
	if changed {
		if g.Revision == math.MaxInt64 {
			return DAG{}, kernel.ErrConflict
		}
		if err := s.UpdateDAGHead(ctx, g, g.CurrentCycle, g.Revision+1); err != nil {
			return DAG{}, err
		}
		g.Revision++
		if err := s.AppendDAGChanged(ctx, g, "cycle_progressed", at); err != nil {
			return DAG{}, err
		}
	}
	return g, nil
}
func ConsumeDAGEventTx(ctx context.Context, s DAGStore, wid, eventID string) (string, error) {
	if s == nil || !runUUID.MatchString(wid) || !runUUID.MatchString(eventID) {
		return "", kernel.ErrInvalid
	}
	e, err := s.ReadDAGResultEvent(ctx, wid, eventID)
	if err != nil {
		return "", err
	}
	g, err := s.LockDAG(ctx, wid, e.GraphID)
	if err != nil {
		return "", err
	}
	if outcome, found, err := s.FindDAGInbox(ctx, e); err != nil || found {
		return outcome, err
	}
	outcome := "stale"
	if e.Cycle == g.CurrentCycle {
		if _, err := reconcileDAG(ctx, s, g); err != nil {
			return "", err
		}
		outcome = "applied"
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return "", err
	}
	if err := s.InsertDAGInbox(ctx, e, outcome, at); err != nil {
		return "", err
	}
	return outcome, nil
}
func SaveDAGCheckpointTx(ctx context.Context, s DAGStore, r JobResult, outputDigest string) error {
	if s == nil || r.Status != "succeeded" || !dagDigest.MatchString(outputDigest) || !runUUID.MatchString(r.ID) || !runUUID.MatchString(r.WorkspaceID) {
		return kernel.ErrInvalid
	}
	if old, found, err := s.FindDAGCheckpoint(ctx, r.WorkspaceID, r.ID); err != nil {
		return err
	} else if found {
		if old.OutputDigest != outputDigest {
			return kernel.ErrConflict
		}
		return nil
	}
	origin, err := s.DAGCheckpointOrigin(ctx, r)
	if err != nil {
		return err
	}
	if origin.Cycle != origin.Graph.CurrentCycle {
		return kernel.ErrConflict
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return err
	}
	return s.InsertDAGCheckpoint(ctx, origin, r, DAGCheckpoint{ResultID: r.ID, InputDigest: origin.Node.InputDigest, SpecDigest: origin.Node.SpecDigest, OutputDigest: outputDigest}, at)
}
func RequireDAGCheckpointReceiptTx(ctx context.Context, s DAGStore, wid, resultID, digest string) error {
	if s == nil || !runUUID.MatchString(wid) || !runUUID.MatchString(resultID) || !dagDigest.MatchString(digest) {
		return kernel.ErrInvalid
	}
	cp, found, err := s.FindDAGCheckpoint(ctx, wid, resultID)
	if err != nil {
		return err
	}
	if !found || cp.OutputDigest != digest {
		return kernel.ErrConflict
	}
	return nil
}
