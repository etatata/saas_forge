package monitoring

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

type taskMemory struct {
	items    []TaskSummary
	outcomes TaskOutcomeSummary
	err      error
}

func (m taskMemory) WorkspaceExists(context.Context, string) (bool, error) { return true, nil }
func (m taskMemory) ListTasks(context.Context, TaskListRequest, []TaskCreationWindow, *TaskPosition, int) ([]TaskSummary, time.Time, error) {
	return m.items, time.Now(), m.err
}
func (m taskMemory) CountTaskOutcomes(context.Context, TaskCohort) (TaskOutcomeSummary, error) {
	return m.outcomes, m.err
}
func (m taskMemory) ReadTaskTimeline(context.Context, string, *creation.TaskTimelinePosition, int) (TaskTimeline, error) {
	return TaskTimeline{}, m.err
}

func TestTaskPageSeparatesBatchSummaryFromVideoDenominator(t *testing.T) {
	reader := taskMemory{items: []TaskSummary{{ID: kernel.NewID(), Kind: "single", CreatedAt: time.Now()}, {ID: kernel.NewID(), Kind: "batch_parent", CountsAsVideo: true, CreatedAt: time.Now()}, {ID: kernel.NewID(), Kind: "variant", CreatedAt: time.Now()}}}
	svc := NewTasks(func(ctx context.Context, p string, fn func(TaskReader) error) error {
		if p != permissions.VideoTaskRead {
			t.Fatal("wrong permission")
		}
		return fn(reader)
	}, kernel.NewID())
	out, err := svc.ListWorkspace(context.Background(), kernel.NewID(), "", 20)
	if err != nil || len(out.Items) != 3 || !out.Items[0].CountsAsVideo || out.Items[1].CountsAsVideo || !out.Items[2].CountsAsVideo {
		t.Fatal("wrong task denominator", out, err)
	}
}
func TestTaskPageReturnsNoPartialDataOnTransactionFailure(t *testing.T) {
	want := errors.New("synthetic commit/read failure")
	svc := NewTasks(func(ctx context.Context, _ string, fn func(TaskReader) error) error {
		if err := fn(taskMemory{items: []TaskSummary{{ID: kernel.NewID()}}}); err != nil {
			return err
		}
		return want
	}, kernel.NewID())
	out, err := svc.ListWorkspace(context.Background(), kernel.NewID(), "", 20)
	if !errors.Is(err, want) || len(out.Items) != 0 || out.PageInfo.NextCursor != nil {
		t.Fatal("partial metadata escaped failed transaction", out, err)
	}
}

func TestTaskOutcomesSeparatesTechnicalRateFromTerminalCoverage(t *testing.T) {
	at := time.Date(2026, time.November, 19, 1, 0, 0, 0, time.UTC)
	reader := taskMemory{outcomes: TaskOutcomeSummary{
		ReadAt: at, Total: 100, Succeeded: 72, Failed: 8, Canceled: 5, UserNotContinued: 5,
	}}
	svc := NewTasks(func(ctx context.Context, permission string, fn func(TaskReader) error) error {
		if permission != permissions.VideoTaskRead {
			t.Fatal("wrong summary permission", permission)
		}
		return fn(reader)
	}, kernel.NewID())
	filter := TaskCohort{CreatedFrom: at.Add(-24 * time.Hour), CreatedBefore: at}
	got, err := svc.SummarizeOutcomes(context.Background(), filter)
	if err != nil || got.Unfinished != 10 || got.TechnicalSuccessRate == nil || *got.TechnicalSuccessRate != 0.9 ||
		got.TerminalCoverage == nil || *got.TerminalCoverage != 0.9 || got.AsOf != at {
		t.Fatalf("mixed cohort returned incorrect metrics: %+v %v", got, err)
	}
	reader.outcomes = TaskOutcomeSummary{ReadAt: at}
	got, err = svc.SummarizeOutcomes(context.Background(), filter)
	if err != nil || got.TechnicalSuccessRate != nil || got.TerminalCoverage != nil || got.Unfinished != 0 {
		t.Fatalf("empty cohort surfaced a rate: %+v %v", got, err)
	}
}
