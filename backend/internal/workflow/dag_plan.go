package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"sort"

	"dianying.local/backend/internal/kernel"
)

type DAGNodeSpec struct {
	Key, Kind, InputDigest, SpecDigest string
	Parents                            []string
}
type DAGPlan struct{ Nodes []DAGNodeSpec }
type DAGCheckpoint struct{ ResultID, InputDigest, SpecDigest, OutputDigest string }
type DAGNodeFact struct {
	Key, JobID, State, JobState, ResultID, ReusedResultID string
	Checkpoint                                            *DAGCheckpoint
}
type DAGDependencyFailure struct{ Key, Upstream string }
type DAGEvaluation struct {
	Status   string
	States   map[string]string
	Failures []DAGDependencyFailure
}

var dagKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var dagDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// These are protocol size bounds, not an approved production concurrency plan.
func NormalizeDAGPlan(in DAGPlan) (DAGPlan, string, error) {
	if len(in.Nodes) < 1 || len(in.Nodes) > 1024 {
		return DAGPlan{}, "", kernel.ErrInvalid
	}
	p := DAGPlan{Nodes: make([]DAGNodeSpec, len(in.Nodes))}
	seen := map[string]bool{}
	edges := 0
	for i, n := range in.Nodes {
		if !dagKey.MatchString(n.Key) || seen[n.Key] || !workflowCode.MatchString(n.Kind) || n.Kind == "stage_start" || n.Kind == "storyboard_production" || n.Kind == TaskWaitRecoveryKind || n.Kind == MarketingRegenerationKind || !dagDigest.MatchString(n.InputDigest) || !dagDigest.MatchString(n.SpecDigest) {
			return DAGPlan{}, "", kernel.ErrInvalid
		}
		seen[n.Key] = true
		n.Parents = append([]string{}, n.Parents...)
		sort.Strings(n.Parents)
		for j, parent := range n.Parents {
			if !dagKey.MatchString(parent) || parent == n.Key || j > 0 && n.Parents[j-1] == parent {
				return DAGPlan{}, "", kernel.ErrInvalid
			}
		}
		edges += len(n.Parents)
		if edges > 8192 {
			return DAGPlan{}, "", kernel.ErrInvalid
		}
		p.Nodes[i] = n
	}
	for _, n := range p.Nodes {
		for _, parent := range n.Parents {
			if !seen[parent] {
				return DAGPlan{}, "", kernel.ErrInvalid
			}
		}
	}
	sort.Slice(p.Nodes, func(i, j int) bool { return p.Nodes[i].Key < p.Nodes[j].Key })
	if _, err := dagOrder(p); err != nil {
		return DAGPlan{}, "", err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return DAGPlan{}, "", err
	}
	digest := sha256.Sum256(raw)
	return p, hex.EncodeToString(digest[:]), nil
}
func dagOrder(p DAGPlan) ([]string, error) {
	remaining := map[string]int{}
	children := map[string][]string{}
	ready := []string{}
	for _, n := range p.Nodes {
		remaining[n.Key] = len(n.Parents)
		for _, parent := range n.Parents {
			children[parent] = append(children[parent], n.Key)
		}
		if len(n.Parents) == 0 {
			ready = append(ready, n.Key)
		}
	}
	order := []string{}
	for len(ready) > 0 {
		sort.Strings(ready)
		key := ready[0]
		ready = ready[1:]
		order = append(order, key)
		for _, child := range children[key] {
			remaining[child]--
			if remaining[child] == 0 {
				ready = append(ready, child)
			}
		}
	}
	if len(order) != len(p.Nodes) {
		return nil, kernel.ErrInvalid
	}
	return order, nil
}
func EvaluateDAG(in DAGPlan, facts []DAGNodeFact) (DAGEvaluation, error) {
	p, _, err := NormalizeDAGPlan(in)
	if err != nil {
		return DAGEvaluation{}, err
	}
	if len(facts) != len(p.Nodes) {
		return DAGEvaluation{}, kernel.ErrConflict
	}
	byKey := map[string]DAGNodeFact{}
	specs := map[string]DAGNodeSpec{}
	for _, n := range p.Nodes {
		specs[n.Key] = n
	}
	for _, f := range facts {
		if _, ok := specs[f.Key]; !ok || !runUUID.MatchString(f.JobID) {
			return DAGEvaluation{}, kernel.ErrConflict
		}
		if _, ok := byKey[f.Key]; ok {
			return DAGEvaluation{}, kernel.ErrConflict
		}
		switch f.JobState {
		case "queued", "running", "succeeded", "failed", "canceled", "dependency_failed":
		default:
			return DAGEvaluation{}, kernel.ErrConflict
		}
		if (f.JobState == "succeeded" || f.JobState == "failed") && !runUUID.MatchString(f.ResultID) {
			return DAGEvaluation{}, kernel.ErrConflict
		}
		if f.ReusedResultID != "" && (f.JobState != "succeeded" || f.ResultID != f.ReusedResultID || f.Checkpoint == nil) {
			return DAGEvaluation{}, kernel.ErrConflict
		}
		byKey[f.Key] = f
	}
	out := DAGEvaluation{Status: "queued", States: map[string]string{}, Failures: []DAGDependencyFailure{}}
	order, _ := dagOrder(p)
	for _, key := range order {
		f := byKey[key]
		state := f.JobState
		if state == "queued" {
			state = "ready"
			bad := ""
			for _, parent := range specs[key].Parents {
				switch out.States[parent] {
				case "failed", "canceled", "dependency_failed":
					if bad == "" {
						bad = parent
					}
				case "succeeded":
				default:
					state = "blocked"
				}
			}
			if bad != "" {
				state = "dependency_failed"
				out.Failures = append(out.Failures, DAGDependencyFailure{Key: key, Upstream: bad})
			}
		}
		out.States[key] = state
	}
	allTerminal, failed, canceled, started := true, false, false, false
	for _, state := range out.States {
		switch state {
		case "succeeded":
			started = true
		case "failed", "dependency_failed":
			failed = true
			started = true
		case "canceled":
			canceled = true
			started = true
		default:
			allTerminal = false
			if state == "running" {
				started = true
			}
		}
	}
	if allTerminal {
		out.Status = "succeeded"
		if failed {
			out.Status = "failed"
		} else if canceled {
			out.Status = "canceled"
		}
	} else if started {
		out.Status = "running"
	}
	return out, nil
}
