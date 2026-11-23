package monitoring

import (
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/workflow"
)

func TestTaskReportTimingUsesElapsedUnionAndTerminalBoundary(t *testing.T) {
	base := time.Date(2026, 11, 19, 5, 0, 0, 0, time.UTC)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	end, lease := at(9), at(20)
	items := []TaskReportItem{
		{ID: "parallel", WorkspaceID: "space", CreatedAt: base, Outcome: "succeeded", OutcomeAt: &end},
		{ID: "legacy", WorkspaceID: "space", CreatedAt: base, Outcome: "unfinished"},
		{ID: "no-run", WorkspaceID: "space", CreatedAt: base, Outcome: "unfinished"},
	}
	parallel := workflow.ReportRunKey{WorkspaceID: "space", RunID: "parallel-run"}
	legacy := workflow.ReportRunKey{WorkspaceID: "space", RunID: "legacy-run"}
	runs := []workflow.CostReportRun{
		{CostReportTask: workflow.CostReportTask{WorkspaceID: "space", TaskID: "parallel"}, RunID: parallel.RunID},
		{CostReportTask: workflow.CostReportTask{WorkspaceID: "space", TaskID: "legacy"}, RunID: legacy.RunID},
	}
	firstReady, secondReady := at(0), at(1)
	facts := []workflow.JobTimingFact{
		{ReportRunKey: parallel, JobID: "a", JobCreatedAt: base, Kind: "registered", ReadyAt: &firstReady, At: at(0), Revision: 1},
		{ReportRunKey: parallel, JobID: "a", JobCreatedAt: base, Kind: "claimed", LeaseUntil: &lease, At: at(2), Revision: 3, Fence: 1},
		{ReportRunKey: parallel, JobID: "a", JobCreatedAt: base, Kind: "closed", At: at(8), Revision: 5, Fence: 1},
		{ReportRunKey: parallel, JobID: "b", JobCreatedAt: base, Kind: "registered", ReadyAt: &secondReady, At: at(1), Revision: 2},
		{ReportRunKey: parallel, JobID: "b", JobCreatedAt: base, Kind: "claimed", LeaseUntil: &lease, At: at(4), Revision: 4, Fence: 1},
		{ReportRunKey: parallel, JobID: "b", JobCreatedAt: base, Kind: "closed", At: at(10), Revision: 6, Fence: 1},
		{ReportRunKey: legacy, JobID: "old", JobCreatedAt: base},
	}
	provider := []ai.ProviderTimingFact{
		{JobID: "a", AttemptID: "first", Direction: ai.EvidenceResponse, RecordedAt: at(6), Timing: ai.ProviderTransportTiming{From: at(1), Before: at(6)}},
		{JobID: "b", AttemptID: "second", Direction: ai.EvidenceResponse, RecordedAt: at(10), Timing: ai.ProviderTransportTiming{From: at(4), Before: at(10)}},
		{JobID: "old", AttemptID: "legacy", SubmissionState: "submitting", RecordedAt: at(4)},
	}
	if err := SetTaskTimings(items, TaskReportTimingSource{Runs: runs, Jobs: facts, Provider: provider}, at(12)); err != nil {
		t.Fatal(err)
	}
	expectMillis(t, items[0].Timing.QueueMs, 4000)
	expectMillis(t, items[0].Timing.ExecutionMs, 7000)
	expectMillis(t, items[0].Timing.ElapsedMs, 9000)
	expectMillis(t, items[0].Timing.ProviderWaitMs, 8000)
	if items[1].Timing.QueueMs != nil || items[1].Timing.ExecutionMs != nil {
		t.Fatalf("legacy job reported exact timings: %+v", items[1].Timing)
	}
	if items[1].Timing.ProviderWaitMs != nil {
		t.Fatal("legacy submission exposed measured provider waiting")
	}
	expectMillis(t, items[1].Timing.ElapsedMs, 12000)
	expectMillis(t, items[2].Timing.QueueMs, 0)
	expectMillis(t, items[2].Timing.ExecutionMs, 0)
	expectMillis(t, items[2].Timing.ElapsedMs, 12000)
	expectMillis(t, items[2].Timing.ProviderWaitMs, 0)
}

func TestTaskReportTimingStopsSupersededScopeBeforeLateLease(t *testing.T) {
	base := time.Date(2026, 11, 19, 5, 0, 0, 0, time.UTC)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	firstReady, secondReady, lease := at(0), at(4), at(20)
	task := workflow.CostReportTask{WorkspaceID: "space", TaskID: "original"}
	key := workflow.ReportRunKey{WorkspaceID: task.WorkspaceID, RunID: "shared-run"}
	oldScope := workflow.JobTimingScope{WorkspaceID: task.WorkspaceID, RootJobID: "preview", Cycle: 1}
	newScope := workflow.JobTimingScope{WorkspaceID: task.WorkspaceID, RootJobID: "production", Cycle: 1}
	items := []TaskReportItem{{ID: task.TaskID, WorkspaceID: task.WorkspaceID, CreatedAt: base, Outcome: "unfinished"}}
	facts := []workflow.JobTimingFact{
		{ReportRunKey: key, Scope: oldScope, JobID: "old", JobCreatedAt: base, Kind: "registered", ReadyAt: &firstReady, At: at(0), Revision: 1},
		{ReportRunKey: key, Scope: oldScope, JobID: "old", JobCreatedAt: base, Kind: "claimed", LeaseUntil: &lease, At: at(6), Revision: 4, Fence: 1},
		{ReportRunKey: key, Scope: newScope, JobID: "new", JobCreatedAt: at(4), Kind: "registered", ReadyAt: &secondReady, At: at(4), Revision: 2},
		{ReportRunKey: key, Scope: newScope, JobID: "new", JobCreatedAt: at(4), Kind: "claimed", LeaseUntil: &lease, At: at(5), Revision: 3, Fence: 1},
		{ReportRunKey: key, Scope: newScope, JobID: "new", JobCreatedAt: at(4), Kind: "closed", At: at(9), Revision: 5, Fence: 1},
	}
	timingKey := creation.TaskTimingKey{WorkspaceID: task.WorkspaceID, TaskID: task.TaskID}
	source := TaskReportTimingSource{
		Runs: []workflow.CostReportRun{{CostReportTask: task, RunID: key.RunID}}, Jobs: facts,
		Outcomes: []creation.TaskTimingEvent{
			{TaskTimingKey: timingKey, ScopeID: oldScope.RootJobID, Cycle: 0, Status: "queued", RecordedAt: at(0)},
			{TaskTimingKey: timingKey, ScopeID: newScope.RootJobID, Cycle: newScope.Cycle, Status: "queued", RecordedAt: at(4)},
		},
		Provider: []ai.ProviderTimingFact{
			{JobID: "old", AttemptID: "stale", Direction: ai.EvidenceResponse, RecordedAt: at(8), Timing: ai.ProviderTransportTiming{From: at(6), Before: at(8)}},
			{JobID: "new", AttemptID: "live", Direction: ai.EvidenceResponse, RecordedAt: at(8), Timing: ai.ProviderTransportTiming{From: at(5), Before: at(8)}},
		},
	}
	if err := SetTaskTimings(items, source, at(10)); err != nil {
		t.Fatal(err)
	}
	expectMillis(t, items[0].Timing.QueueMs, 5000)
	expectMillis(t, items[0].Timing.ExecutionMs, 4000)
	expectMillis(t, items[0].Timing.ElapsedMs, 10000)
	expectMillis(t, items[0].Timing.ProviderWaitMs, 3000)
}

func expectMillis(t *testing.T, got *int64, want int64) {
	t.Helper()
	if got == nil || *got != want {
		if got == nil {
			t.Fatalf("wanted %d milliseconds, got unknown", want)
		}
		t.Fatalf("wanted %d milliseconds, got %d", want, *got)
	}
}
