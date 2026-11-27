package ai

import (
	"errors"
	"testing"
	"time"

	"saasforge.local/backend/internal/kernel"
)

func controlPolicy() ExecutionControlPolicy {
	return ExecutionControlPolicy{Version: ExecutionControlV1, QueueLimit: 100, WorkspaceSlots: 1, MaxAttempts: 2, MaxChecks: 100, QueueWait: 15 * time.Minute, ExternalWait: 15 * time.Minute, RiskWait: 24 * time.Hour, BackoffInitial: time.Second, BackoffMax: time.Minute}
}

func TestExecutionControlRejectsMissingUnknownAndUnboundedPolicy(t *testing.T) {
	for _, kind := range []string{"version", "queue", "workspace", "attempts", "checks", "queue_wait", "external_wait", "risk_wait", "backoff"} {
		p := controlPolicy()
		switch kind {
		case "version":
			p.Version = "future-rule"
		case "queue":
			p.QueueLimit = 0
		case "workspace":
			p.WorkspaceSlots = 0
		case "attempts":
			p.MaxAttempts = 3
		case "checks":
			p.MaxChecks = 0
		case "queue_wait":
			p.QueueWait = 0
		case "external_wait":
			p.ExternalWait = 31 * time.Minute
		case "risk_wait":
			p.RiskWait = 25 * time.Hour
		case "backoff":
			p.BackoffInitial = 0
		}
		v, now := controlView()
		if _, e := PlanExecutionControl(p, v, ExecutionQueueState{}, now); !errors.Is(e, kernel.ErrInvalid) {
			t.Fatal("unsafe policy defaulted to executable", kind, e)
		}
	}
}
func controlView() (ExecutionControlView, time.Time) {
	now := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	return ExecutionControlView{Ticket: ExecutionTicket{ExecutionControlInput: ExecutionControlInput{WorkspaceID: kernel.NewID(), AttemptID: kernel.NewID(), ItemKey: "shot-1", QuerySupported: true}, Reference: "m1-control-fixture", EnqueuedAt: now}}, now
}

// Without persisted workspace turns an early workspace could monopolize one slot.
func TestExecutionControlSelectsFairWorkspaceBeforeOlderSameWorkspaceItem(t *testing.T) {
	v, now := controlView()
	other := kernel.NewID()
	q := ExecutionQueueState{AccountSlots: 1, WorkspaceActive: map[string]int{}, Candidates: []ExecutionCandidate{
		{WorkspaceID: v.Ticket.WorkspaceID, AttemptID: v.Ticket.AttemptID, EnqueuedAt: now, ExpiresAt: now.Add(15 * time.Minute), LastTurn: 1},
		{WorkspaceID: other, AttemptID: kernel.NewID(), EnqueuedAt: now.Add(time.Second), ExpiresAt: now.Add(15 * time.Minute), LastTurn: 0},
	}}
	d, err := PlanExecutionControl(controlPolicy(), v, q, now.Add(2*time.Second))
	if err != nil || d.Action != "wait" {
		t.Fatal("older workspace bypassed a waiting peer", d, err)
	}
	q.Candidates = q.Candidates[:1]
	d, err = PlanExecutionControl(controlPolicy(), v, q, now.Add(2*time.Second))
	if err != nil || d.Action != "submit" {
		t.Fatal("eligible original item could not advance", d, err)
	}
	for _, cause := range []string{"account", "workspace", "unknown"} {
		q.Active, q.Unknown, q.WorkspaceActive[v.Ticket.WorkspaceID] = 0, false, 0
		switch cause {
		case "account":
			q.Active = 1
		case "workspace":
			q.WorkspaceActive[v.Ticket.WorkspaceID] = 1
		case "unknown":
			q.Unknown = true
		}
		d, err = PlanExecutionControl(controlPolicy(), v, q, now.Add(2*time.Second))
		if err != nil || d.Action != "wait" {
			t.Fatal("capacity or unknown hold bypassed", cause, d, err)
		}
	}
}

// Business timeout cannot free a native unknown slot; only the fixed risk end does.
func TestExecutionControlKeepsUnknownUntilFixedRiskDeadline(t *testing.T) {
	v, now := controlView()
	v.Ticket.AdmittedAt = now
	v.NativeState = "unknown"
	p := controlPolicy()
	d, err := PlanExecutionControl(p, v, ExecutionQueueState{}, now.Add(p.ExternalWait))
	if err != nil || d.Action != "reconcile" || !d.HoldSlot || !d.BusinessTimedOut || !d.NextCheckAt.Equal(now.Add(p.RiskWait)) {
		t.Fatal("business timeout released native uncertainty", d, err)
	}
	d, err = PlanExecutionControl(p, v, ExecutionQueueState{}, now.Add(p.RiskWait))
	if err != nil || d.Action != "risk_closed" || d.HoldSlot || d.AllowPublish || d.AllowCharge {
		t.Fatal("finite risk close missing", d, err)
	}
	v.Ticket.CloseReason = "risk_closed"
	v.NativeState = "succeeded"
	d, err = PlanExecutionControl(p, v, ExecutionQueueState{}, now.Add(p.RiskWait+time.Second))
	if err != nil || d.Action != "closed" || d.AllowPublish || d.AllowCharge {
		t.Fatal("late success reopened closed business", d, err)
	}
}

func TestExecutionControlOnlyQueriesKnownOriginalTaskWithFiniteBackoff(t *testing.T) {
	v, now := controlView()
	p := controlPolicy()
	v.Ticket.AdmittedAt = now
	v.NativeState = "unknown"
	v.ExternalID = "original-task"
	d, err := PlanExecutionControl(p, v, ExecutionQueueState{}, now)
	if err != nil || d.Action != "query" || d.ExternalID != "original-task" || !d.NextCheckAt.Equal(now.Add(time.Second)) {
		t.Fatal(d, err)
	}
	v.Ticket.QueryChecks = 10
	d, err = PlanExecutionControl(p, v, ExecutionQueueState{}, now)
	if err != nil || d.Action != "query" || !d.NextCheckAt.Equal(now.Add(time.Minute)) {
		t.Fatal("backoff not capped", d, err)
	}
	v.Ticket.QueryChecks = p.MaxChecks
	d, err = PlanExecutionControl(p, v, ExecutionQueueState{}, now)
	if err != nil || d.Action != "reconcile" || !d.HoldSlot {
		t.Fatal("check limit allowed more HTTP or freed slot", d, err)
	}
	v.Ticket.QueryChecks = 0
	v.Ticket.QuerySupported = false
	d, err = PlanExecutionControl(p, v, ExecutionQueueState{}, now)
	if err != nil || d.Action != "reconcile" {
		t.Fatal("unverified query capability enabled", d, err)
	}
}

func TestExecutionControlStopsQueuedAndAttemptExhaustedWorkWithoutSending(t *testing.T) {
	v, now := controlView()
	p := controlPolicy()
	d, err := PlanExecutionControl(p, v, ExecutionQueueState{}, now.Add(p.QueueWait))
	if err != nil || d.Action != "queue_expired" || d.HoldSlot {
		t.Fatal(d, err)
	}
	v.SentAttempts = 2
	d, err = PlanExecutionControl(p, v, ExecutionQueueState{}, now)
	if err != nil || d.Action != "attempt_limit" {
		t.Fatal("new job reset logical item attempts", d, err)
	}
}

func TestExecutionControlCancellationDoesNotInventNativeCancellation(t *testing.T) {
	v, now := controlView()
	p := controlPolicy()
	v.Ticket.CancelRequested = true
	d, err := PlanExecutionControl(p, v, ExecutionQueueState{}, now)
	if err != nil || d.Action != "canceled" || d.HoldSlot {
		t.Fatal("unsubmitted work could not cancel", d, err)
	}
	v.Ticket.AdmittedAt = now
	v.NativeState = "accepted"
	v.ExternalID = "original-task"
	d, err = PlanExecutionControl(p, v, ExecutionQueueState{}, now)
	if err != nil || d.Action != "query" || !d.HoldSlot {
		t.Fatal("cancel request became confirmed native cancel", d, err)
	}
}

func TestExecutionControlLateTerminalCannotBeatAnOverdueRiskSweep(t *testing.T) {
	v, now := controlView()
	p := controlPolicy()
	v.Ticket.AdmittedAt = now
	v.NativeState = "succeeded"
	// No close event yet: the elapsed bound must still deny late publication/charge.
	d, err := PlanExecutionControl(p, v, ExecutionQueueState{}, now.Add(p.RiskWait+time.Second))
	if err != nil || d.Action != "risk_closed" || d.AllowPublish || d.AllowCharge {
		t.Fatal("late success bypassed effective risk deadline", d, err)
	}
}

func TestExecutionControlBusinessTimeoutUsesTerminalObservationTime(t *testing.T) {
	v, now := controlView()
	p := controlPolicy()
	v.Ticket.AdmittedAt = now
	v.NativeState = "succeeded"
	v.NativeObservedAt = now.Add(time.Second)
	d, e := PlanExecutionControl(p, v, ExecutionQueueState{}, now.Add(p.ExternalWait+time.Minute))
	if e != nil || d.Action != "completed" || d.BusinessTimedOut {
		t.Fatal("late sweep misclassified timely terminal", d, e)
	}
	v.NativeObservedAt = now.Add(p.ExternalWait + time.Second)
	d, e = PlanExecutionControl(p, v, ExecutionQueueState{}, v.NativeObservedAt)
	if e != nil || d.Action != "completed" || !d.BusinessTimedOut {
		t.Fatal("late terminal lost business timeout", d, e)
	}
}

func TestExecutionControlClosedLogicalItemCannotRestartWithAnotherAttempt(t *testing.T) {
	v, now := controlView()
	v.SentAttempts = 1
	v.ItemClosed = true
	d, e := PlanExecutionControl(controlPolicy(), v, ExecutionQueueState{AccountSlots: 1, Candidates: []ExecutionCandidate{{WorkspaceID: v.Ticket.WorkspaceID, AttemptID: v.Ticket.AttemptID, EnqueuedAt: now, ExpiresAt: now.Add(time.Minute)}}}, now)
	if e != nil || d.Action != "scope_closed" || d.HoldSlot {
		t.Fatal("new attempt reopened closed logical item", d, e)
	}
}

func TestExecutionControlClosedItemDeniesAlreadyAdmittedLateOutput(t *testing.T) {
	v, now := controlView()
	v.Ticket.AdmittedAt = now
	v.NativeState = "succeeded"
	v.NativeObservedAt = now.Add(time.Second)
	v.ItemClosed = true
	d, e := PlanExecutionControl(controlPolicy(), v, ExecutionQueueState{}, now.Add(time.Second))
	if e != nil || d.Action != "completed" || d.AllowPublish || d.AllowCharge {
		t.Fatal("closed logical item still delivered/charged its active attempt", d, e)
	}
}
