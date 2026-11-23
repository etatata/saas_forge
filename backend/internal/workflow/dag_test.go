package workflow

import (
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func testDAGPlan() DAGPlan {
	h := strings.Repeat("a", 64)
	return DAGPlan{Nodes: []DAGNodeSpec{{Key: "frame", Kind: "local_fixture", InputDigest: h, SpecDigest: h}, {Key: "shot", Kind: "local_fixture", InputDigest: h, SpecDigest: h, Parents: []string{"frame"}}, {Key: "compose", Kind: "local_fixture", InputDigest: h, SpecDigest: h, Parents: []string{"shot"}}}}
}
func TestDAGPlanCanonicalizesOrderAndRejectsCyclesOrOpenEdges(t *testing.T) {
	p := testDAGPlan()
	sorted, digest, err := NormalizeDAGPlan(p)
	if err != nil || len(digest) != 64 || len(sorted.Nodes) != 3 {
		t.Fatal("valid DAG rejected", err)
	}
	p.Nodes[0], p.Nodes[2] = p.Nodes[2], p.Nodes[0]
	_, other, err := NormalizeDAGPlan(p)
	if err != nil || other != digest {
		t.Fatal("same DAG changed identity with traversal order", err)
	}
	for _, change := range []func(*DAGPlan){
		func(p *DAGPlan) { p.Nodes[0].Parents = []string{"compose"} },
		func(p *DAGPlan) { p.Nodes[1].Parents = []string{"missing"} },
		func(p *DAGPlan) { p.Nodes[1].Parents = []string{"frame", "frame"} },
		func(p *DAGPlan) { p.Nodes[2].Key = "shot" },
		func(p *DAGPlan) { p.Nodes[0].InputDigest = "private prompt" },
	} {
		p := testDAGPlan()
		change(&p)
		if _, _, err := NormalizeDAGPlan(p); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatal("invalid DAG accepted", err)
		}
	}
}
func TestTaskWaitRecoveryDAGOnlyProjectsApprovedPreviewFrames(t *testing.T) {
	digest := strings.Repeat("a", 64)
	plan := DAGPlan{Nodes: []DAGNodeSpec{
		{Key: "frame_0", Kind: "keyframe", InputDigest: digest, SpecDigest: digest},
		{Key: "frame_1", Kind: "keyframe", InputDigest: digest, SpecDigest: digest},
	}}
	terms := TaskWaitRecoveryTerms{Source: TaskWaitRecoverySource{CommandKind: "stage_start", Nodes: []TaskWaitRecoveryNode{
		{Key: "frame_0", State: "succeeded"}, {Key: "frame_1", State: "failed"},
	}}, Demand: TaskWaitRecoveryDemand{Nodes: []TaskWaitDemandNode{{NodeKey: "frame_1", ItemKey: "shot-b"}}}}
	recovered, _, err := projectTaskWaitRecoveryDAG(plan, terms)
	if err != nil || len(recovered.Nodes) != 1 || recovered.Nodes[0].Key != "frame_1" || recovered.Nodes[0].Kind != TaskWaitRecoveryKeyframe {
		t.Fatal("preview recovery did not preserve the exact unfinished frame", recovered, err)
	}
	terms.Demand.Nodes[0] = TaskWaitDemandNode{NodeKey: "frame_0", ItemKey: "shot-a"}
	if recovered, _, err := projectTaskWaitRecoveryDAG(plan, terms); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("preview recovery could requeue a completed frame", recovered, err)
	}
}

func TestTaskWaitRecoveryStartsProductionUsingTheConfirmedPlan(t *testing.T) {
	digest := strings.Repeat("a", 64)
	preview := DAGPlan{Nodes: []DAGNodeSpec{{Key: "frame_0", Kind: "keyframe", InputDigest: digest, SpecDigest: digest}}}
	production := DAGPlan{Nodes: []DAGNodeSpec{
		{Key: "video_0", Kind: "video", InputDigest: digest, SpecDigest: digest},
		{Key: "compose", Kind: "compose", InputDigest: digest, SpecDigest: digest, Parents: []string{"video_0"}},
	}}
	terms := TaskWaitRecoveryTerms{
		Source:     TaskWaitRecoverySource{CommandKind: "stage_start", Nodes: []TaskWaitRecoveryNode{{Key: "frame_0", State: "succeeded"}}},
		Demand:     TaskWaitRecoveryDemand{Nodes: []TaskWaitDemandNode{{NodeKey: "video_0", ItemKey: "shot-a"}}},
		Storyboard: &TaskWaitRecoveryProduction{Plan: production},
	}
	plan, _, err := projectTaskWaitRecoveryDAG(preview, terms)
	if err != nil || len(plan.Nodes) != 2 || plan.Nodes[0].Kind != TaskWaitRecoveryCompose || plan.Nodes[1].Kind != TaskWaitRecoveryVideo {
		t.Fatal("new production projected preview nodes or lost its composition", plan, err)
	}
	terms.Source.Nodes[0].State = "failed"
	if _, _, err := projectTaskWaitRecoveryDAG(preview, terms); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("production was accepted without a completed preview", err)
	}
	terms.Source.Nodes[0].State = "succeeded"
	terms.Demand.Nodes[0].NodeKey = "frame_0"
	if _, _, err := projectTaskWaitRecoveryDAG(preview, terms); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("a preview node supplied production funding", err)
	}
}

func TestDAGDependencyFailureClosesDescendantsWithoutCallingThemCanceled(t *testing.T) {
	p := testDAGPlan()
	for _, upstream := range []string{"failed", "canceled"} {
		facts := []DAGNodeFact{{Key: "frame", JobID: kernel.NewID(), JobState: upstream, ResultID: kernel.NewID()}, {Key: "shot", JobID: kernel.NewID(), JobState: "queued"}, {Key: "compose", JobID: kernel.NewID(), JobState: "queued"}}
		out, err := EvaluateDAG(p, facts)
		if err != nil || out.States["shot"] != "dependency_failed" || out.States["compose"] != "dependency_failed" || out.Status != "failed" || len(out.Failures) != 2 {
			t.Fatal("unreachable dependency remained live or counted as cancellation", upstream, out, err)
		}
	}
}
func TestDAGOnlyReleasesNodesWhoseParentsHaveSucceeded(t *testing.T) {
	p := testDAGPlan()
	facts := []DAGNodeFact{{Key: "frame", JobID: kernel.NewID(), JobState: "running"}, {Key: "shot", JobID: kernel.NewID(), JobState: "queued"}, {Key: "compose", JobID: kernel.NewID(), JobState: "queued"}}
	out, err := EvaluateDAG(p, facts)
	if err != nil || out.States["shot"] != "blocked" || out.States["compose"] != "blocked" || out.Status != "running" {
		t.Fatal(out, err)
	}
	facts[0].JobState = "succeeded"
	facts[0].ResultID = kernel.NewID()
	out, err = EvaluateDAG(p, facts)
	if err != nil || out.States["shot"] != "ready" || out.States["compose"] != "blocked" {
		t.Fatal(out, err)
	}
}
