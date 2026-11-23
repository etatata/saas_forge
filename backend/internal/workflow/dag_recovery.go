package workflow

import (
	"context"
	"math"

	"dianying.local/backend/internal/kernel"
)

func RecoverDAGTx(ctx context.Context, s DAGStore, in DAGRecoveryRequest, checks DAGRecoveryChecks) (DAGRecoveryReceipt, error) {
	if s == nil || checks.Authorize == nil || checks.Reusable == nil || in.SourceCycle < 1 || !runUUID.MatchString(in.WorkspaceID) || !runUUID.MatchString(in.GraphID) || !runUUID.MatchString(in.ActionID) || !runUUID.MatchString(in.ActorID) {
		return DAGRecoveryReceipt{}, kernel.ErrInvalid
	}
	before, err := s.ReadDAG(ctx, in.WorkspaceID, in.GraphID)
	if err != nil {
		return DAGRecoveryReceipt{}, err
	}
	// The gate may lock the project, so it runs before taking run/graph locks.
	if err := checks.Authorize(ctx, before.Scope); err != nil {
		return DAGRecoveryReceipt{}, err
	}
	g, err := s.LockDAG(ctx, in.WorkspaceID, in.GraphID)
	if err != nil {
		return DAGRecoveryReceipt{}, err
	}
	if g.Scope != before.Scope {
		return DAGRecoveryReceipt{}, kernel.ErrConflict
	}
	if old, found, err := s.FindDAGRecovery(ctx, in); err != nil {
		return DAGRecoveryReceipt{}, err
	} else if found {
		if old.DAGRecoveryRequest != in {
			return DAGRecoveryReceipt{}, kernel.ErrConflict
		}
		return old, nil
	}
	if g.CurrentCycle != in.SourceCycle || g.CurrentCycle == math.MaxInt64 || g.Revision == math.MaxInt64 || g.RunStatus == "succeeded" {
		return DAGRecoveryReceipt{}, kernel.ErrConflict
	}
	g, err = reconcileDAG(ctx, s, g)
	if err != nil {
		return DAGRecoveryReceipt{}, err
	}
	if g.Revision == math.MaxInt64 {
		return DAGRecoveryReceipt{}, kernel.ErrConflict
	}
	status, err := s.ReadDAGCycleStatus(ctx, g, g.CurrentCycle)
	if err != nil {
		return DAGRecoveryReceipt{}, err
	}
	if status != "failed" && status != "canceled" {
		return DAGRecoveryReceipt{}, kernel.ErrConflict
	}
	p, err := readDAGPlan(ctx, s, g)
	if err != nil {
		return DAGRecoveryReceipt{}, err
	}
	facts, err := s.ReadDAGNodes(ctx, g, g.CurrentCycle)
	if err != nil {
		return DAGRecoveryReceipt{}, err
	}
	byKey := map[string]DAGNodeFact{}
	specs := map[string]DAGNodeSpec{}
	for _, f := range facts {
		byKey[f.Key] = f
	}
	for _, n := range p.Nodes {
		specs[n.Key] = n
	}
	reused := map[string]bool{}
	next := map[string]DAGNodeFact{}
	var newJobs []DAGNodeSpec
	order, _ := dagOrder(p)
	for _, key := range order {
		n, f := specs[key], byKey[key]
		parentsReused := true
		for _, parent := range n.Parents {
			if !reused[parent] {
				parentsReused = false
			}
		}
		canReuse := false
		if parentsReused && f.JobState == "succeeded" && f.Checkpoint != nil && f.Checkpoint.ResultID == f.ResultID && f.Checkpoint.InputDigest == n.InputDigest && f.Checkpoint.SpecDigest == n.SpecDigest {
			canReuse, err = checks.Reusable(ctx, DAGReuseCandidate{Scope: g.Scope, Node: n, JobID: f.JobID, Checkpoint: *f.Checkpoint, SourceCycle: g.CurrentCycle})
			if err != nil {
				return DAGRecoveryReceipt{}, err
			}
		}
		if canReuse {
			reused[key] = true
			next[key] = DAGNodeFact{Key: key, JobID: f.JobID, State: "succeeded", ReusedResultID: f.ResultID}
		} else {
			if g.Scope.CommandKind == SampleContinuationCommand && n.Kind == "video" && f.JobState == "succeeded" {
				return DAGRecoveryReceipt{}, kernel.ErrConflict
			}
			state := "blocked"
			if parentsReused {
				state = "ready"
			}
			next[key] = DAGNodeFact{Key: key, JobID: kernel.NewID(), State: state}
			newJobs = append(newJobs, n)
		}
	}
	if checks.AuthorizeNew != nil {
		if err := checks.AuthorizeNew(ctx, newJobs); err != nil {
			return DAGRecoveryReceipt{}, err
		}
	}
	at, err := leaseNow(ctx, s)
	if err != nil {
		return DAGRecoveryReceipt{}, err
	}
	if g.RunStatus != "queued" && g.RunStatus != "running" {
		if err := s.ReactivateDAGRun(ctx, g); err != nil {
			return DAGRecoveryReceipt{}, err
		}
		g.RunStatus = "queued"
	}
	num := g.CurrentCycle + 1
	if err := s.InsertDAGCycle(ctx, g, num, g.CurrentCycle, at); err != nil {
		return DAGRecoveryReceipt{}, err
	}
	for _, n := range p.Nodes {
		f := next[n.Key]
		if f.ReusedResultID == "" {
			if err := s.InsertDAGJob(ctx, g, num, n, f.JobID, at); err != nil {
				return DAGRecoveryReceipt{}, err
			}
		}
		if err := s.InsertDAGCycleNode(ctx, g, num, n, f); err != nil {
			return DAGRecoveryReceipt{}, err
		}
	}
	out := DAGRecoveryReceipt{DAGRecoveryRequest: in, TargetCycle: num, CreatedAt: at}
	if err := s.InsertDAGRecovery(ctx, out); err != nil {
		return DAGRecoveryReceipt{}, err
	}
	if err := s.UpdateDAGHead(ctx, g, num, g.Revision+1); err != nil {
		return DAGRecoveryReceipt{}, err
	}
	g.CurrentCycle = num
	g.Revision++
	if err := s.AppendDAGChanged(ctx, g, "cycle_ready", at); err != nil {
		return DAGRecoveryReceipt{}, err
	}
	return out, nil
}
