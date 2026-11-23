package creation

import (
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

func TestTaskWaitUsesFrozenCutoffsAndCurrentRevision(t *testing.T) {
	opened := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	task := TaskOutcome{WorkspaceID: kernel.NewID(), ProjectID: kernel.NewID(), TaskID: kernel.NewID(), RequestID: kernel.NewID(), Kind: "single", Status: "awaiting_confirmation"}
	policy := TaskWaitPolicy{TimeoutVersion: 3, ReminderVersion: 2, TimeoutHours: 72, ReminderHours: 24}
	wait, err := FreezeTaskWait(task, WaitForQuote, policy, opened)
	if err != nil || !wait.RemindAt.Equal(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)) || !wait.ExpiresAt.Equal(time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)) || wait.Policy != policy {
		t.Fatalf("wrong frozen timeout or reminder: %+v, %v", wait, err)
	}
	task.Kind = "batch_parent"
	if _, err := FreezeTaskWait(task, WaitForQuote, policy, opened); err != nil {
		t.Fatalf("batch parent quote wait rejected: %v", err)
	}
	task.Kind = "single"
	for _, tc := range []struct {
		name     string
		now      time.Time
		reminded bool
		want     TaskWaitAction
	}{
		{"before reminder", wait.RemindAt.Add(-time.Microsecond), false, NoTaskWaitAction},
		{"at reminder", wait.RemindAt, false, RemindTaskWait},
		{"already reminded", wait.RemindAt, true, NoTaskWaitAction},
		{"at deadline", wait.ExpiresAt, false, ExpireTaskWait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := wait.NextAction(task, tc.now, tc.reminded); got != tc.want {
				t.Fatalf("action = %q, want %q", got, tc.want)
			}
		})
	}
	task.Revision++
	if got := wait.NextAction(task, wait.ExpiresAt, false); got != NoTaskWaitAction {
		t.Fatalf("stale wait expired a newer task revision: %q", got)
	}
}

func TestTaskWaitRejectsWrongStageAndUsesFullPublishedHourRange(t *testing.T) {
	opened := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	task := TaskOutcome{WorkspaceID: kernel.NewID(), ProjectID: kernel.NewID(), TaskID: kernel.NewID(), RequestID: kernel.NewID(), Kind: "single", Status: "running"}
	policy := TaskWaitPolicy{TimeoutVersion: 1, ReminderVersion: 1, TimeoutHours: 1000000000}
	if _, err := FreezeTaskWait(task, WaitForQuote, policy, opened); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("running task accepted as waiting for its first quote: %v", err)
	}
	task.ScopeID, task.Cycle, task.Revision = kernel.NewID(), 1, 2
	wait, err := FreezeTaskWait(task, WaitForSample, policy, opened)
	if err != nil || wait.ExpiresAt.Unix()-opened.Unix() != 3600000000000 || wait.NextAction(task, wait.ExpiresAt.Add(-time.Microsecond), false) != NoTaskWaitAction {
		t.Fatalf("published hours overflowed or a zero-lead reminder triggered: %+v, %v", wait, err)
	}
	policy.ReminderHours = policy.TimeoutHours
	if _, err := FreezeTaskWait(task, WaitForSample, policy, opened); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("nonordered reminder accepted: %v", err)
	}
}
