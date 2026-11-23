package creation

import (
	"testing"
	"time"
)

func TestTaskControlPlanSeparatesWarningClosureAndOldScope(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000001"
	other := "00000000-0000-4000-8000-000000000002"
	current := TaskOutcome{WorkspaceID: id, TaskID: id, ProjectID: id, RequestID: id, ScopeID: id, Status: "running", Cycle: 1}
	scope := ExecutionScope{WorkspaceID: id, TaskID: id, RootJobID: id, Phase: "preview"}
	source := TaskControlFact{WorkspaceID: id, TaskID: id, ScopeID: id, SourceID: other, Kind: "business_timeout", Cycle: 1, SourceCycle: 1, OccurredAt: time.Now()}
	for _, tc := range []struct {
		name, kind, status, outcome string
		oldRoot, success            bool
	}{{"timeout", "business_timeout", "running", "applied", false, false}, {"cancel_requested", "cancel_requested", "running", "applied", false, false}, {"risk_close", "risk_closed", "failed", "applied", false, false}, {"unsent_cancel", "canceled", "canceled", "applied", false, false}, {"old_scope", "risk_closed", "running", "stale", true, false}, {"already_success", "risk_closed", "succeeded", "ignored", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			c, f := current, source
			f.Kind = tc.kind
			if tc.oldRoot {
				c.ScopeID = other
			}
			if tc.success {
				c.Status = "succeeded"
			}
			p, e := PlanTaskControl(c, scope, f, false)
			if e != nil || p.Status != tc.status || p.Outcome != tc.outcome {
				t.Fatal(p, e)
			}
		})
	}
}

func TestDeferredRootAndChildQueueRetainRunningBusinessState(t *testing.T) {
	for _, root := range []string{"queued", "succeeded"} {
		got, e := EvaluateTaskExecution(TaskExecutionFacts{Phase: "preview", RootStatus: root, ExecutionStatus: "queued", Cycle: 1, WorkStarted: true})
		if e != nil || got != "running" {
			t.Fatal(root, got, e)
		}
	}
}
