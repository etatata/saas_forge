package ai

import (
	"context"
	"errors"
	"saasforge.local/backend/internal/kernel"
	"testing"
	"time"
)

type submissionMemory struct {
	facts    []SubmissionObservation
	attempt  Attempt
	external string
	usage    bool
}

func (m *submissionMemory) LockSubmission(_ context.Context, wid, id string) (Attempt, []SubmissionObservation, error) {
	if wid != m.attempt.WorkspaceID || id != m.attempt.ID {
		return Attempt{}, nil, kernel.ErrNotFound
	}
	return m.attempt, append([]SubmissionObservation{}, m.facts...), nil
}
func (m *submissionMemory) FindExternal(_ context.Context, wid, id string) (ExternalIdentity, bool, error) {
	return ExternalIdentity{WorkspaceID: wid, AttemptID: id, ExternalID: m.external}, m.external != "", nil
}
func (m *submissionMemory) ReadSubmissionHistory(ctx context.Context, wid, id string) ([]SubmissionObservation, error) {
	_, history, err := m.LockSubmission(ctx, wid, id)
	return history, err
}
func (m *submissionMemory) FindNativeUsage(context.Context, string, string) (UsageObservation, bool, error) {
	return UsageObservation{}, m.usage, nil
}
func (m *submissionMemory) AppendSubmission(_ context.Context, x SubmissionObservation) error {
	m.facts = append(m.facts, x)
	return nil
}
func submissionFixture(t *testing.T) (*submissionMemory, context.Context, time.Time) {
	t.Helper()
	m := &attemptMemory{attempts: map[string]Attempt{}, external: map[string]ExternalIdentity{}}
	at := time.Date(2026, 11, 14, 4, 0, 0, 0, time.UTC)
	a, e := PrepareAttemptTx(context.Background(), m, validAttemptInput(), at)
	if e != nil {
		t.Fatal(e)
	}
	return &submissionMemory{attempt: a}, context.Background(), at
}

func TestReplaceableSubmissionRequiresDefiniteOutcome(t *testing.T) {
	for _, tc := range []struct {
		name, state, external string
		replaceable, usage    bool
	}{
		{name: "prepared only", replaceable: true},
		{name: "known but not observed", external: "provider-task"},
		{name: "spent permit without response", state: "submitting"},
		{name: "unknown", state: "unknown"},
		{name: "accepted", state: "accepted", external: "provider-task"},
		{name: "succeeded but not published", state: "succeeded", external: "provider-task"},
		{name: "failure without a provider task is incomplete", state: "failed"},
		{name: "decline with a provider task is contradictory", state: "rejected", external: "provider-task"},
		{name: "provider declined", state: "rejected", replaceable: true},
		{name: "provider failed", state: "failed", external: "provider-task", replaceable: true},
		{name: "failure after recorded successful usage", state: "failed", external: "provider-task", usage: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, ctx, at := submissionFixture(t)
			store.external = tc.external
			store.usage = tc.usage
			if tc.state != "" {
				store.facts = append(store.facts, SubmissionObservation{State: tc.state, ObservedAt: at, ExternalID: tc.external})
			}
			err := RequireReplaceableSubmission(ctx, store, store.attempt.WorkspaceID, store.attempt.ID)
			if tc.replaceable && err != nil || !tc.replaceable && !errors.Is(err, kernel.ErrConflict) {
				t.Fatal("incorrect authority to replace the original submission", err)
			}
		})
	}
}

// Break caught: replaying a persisted submitting marker must never authorize a second POST.
func TestSubmissionRestartNeverReauthorizesAnExternalPost(t *testing.T) {
	m, ctx, at := submissionFixture(t)
	first, e := BeginSubmissionTx(ctx, m, m.attempt.WorkspaceID, m.attempt.ID, at)
	if e != nil || !first {
		t.Fatal(first, e)
	}
	again, e := BeginSubmissionTx(ctx, m, m.attempt.WorkspaceID, m.attempt.ID, at.Add(time.Second))
	if e != nil || again || len(m.facts) != 1 {
		t.Fatal("duplicate POST permit", again, e)
	}
}

// Break caught: unknown cannot silently revert to prepared or report completion without original identity.
func TestSubmissionUnknownRequiresKnownExternalIdentityToRecover(t *testing.T) {
	m, ctx, at := submissionFixture(t)
	_, _ = BeginSubmissionTx(ctx, m, m.attempt.WorkspaceID, m.attempt.ID, at)
	x := SubmissionObservation{ID: kernel.NewID(), WorkspaceID: m.attempt.WorkspaceID, AttemptID: m.attempt.ID, State: "unknown", ObservedAt: at.Add(time.Second)}
	if e := ObserveSubmissionTx(ctx, m, x); e != nil {
		t.Fatal(e)
	}
	if e := ObserveSubmissionTx(ctx, m, x); e != nil || len(m.facts) != 2 {
		t.Fatal("observation replay changed history", e)
	}
	x.ID = kernel.NewID()
	x.State = "accepted"
	x.ObservedAt = at.Add(2 * time.Second)
	if e := ObserveSubmissionTx(ctx, m, x); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("unknown recovered without external identity", e)
	}
	m.external = "provider-task-1"
	x.ExternalID = "provider-task-1"
	if e := ObserveSubmissionTx(ctx, m, x); e != nil {
		t.Fatal(e)
	}
	y := x
	y.ID = kernel.NewID()
	y.State = "succeeded"
	y.ExternalID = "another-task"
	y.ObservedAt = at.Add(3 * time.Second)
	if e := ObserveSubmissionTx(ctx, m, y); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("external identity changed", e)
	}
	y.ExternalID = x.ExternalID
	if e := ObserveSubmissionTx(ctx, m, y); e != nil {
		t.Fatal(e)
	}
	if ok, e := BeginSubmissionTx(ctx, m, y.WorkspaceID, y.AttemptID, y.ObservedAt); e != nil || ok {
		t.Fatal("terminal call resubmitted", ok, e)
	}
}
func TestSubmissionRejectsRewrittenObservationAndTerminalRegression(t *testing.T) {
	m, ctx, at := submissionFixture(t)
	_, _ = BeginSubmissionTx(ctx, m, m.attempt.WorkspaceID, m.attempt.ID, at)
	x := SubmissionObservation{ID: kernel.NewID(), WorkspaceID: m.attempt.WorkspaceID, AttemptID: m.attempt.ID, State: "rejected", ObservedAt: at.Add(time.Second)}
	if e := ObserveSubmissionTx(ctx, m, x); e != nil {
		t.Fatal(e)
	}
	x.State = "unknown"
	if e := ObserveSubmissionTx(ctx, m, x); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("same event rewritten", e)
	}
	x.ID = kernel.NewID()
	if e := ObserveSubmissionTx(ctx, m, x); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("terminal regression", e)
	}
}

func TestSubmissionKnownTaskCanResolveUnknownDirectlyFromQuery(t *testing.T) {
	for _, state := range []string{"succeeded", "failed"} {
		t.Run(state, func(t *testing.T) {
			m, ctx, at := submissionFixture(t)
			_, _ = BeginSubmissionTx(ctx, m, m.attempt.WorkspaceID, m.attempt.ID, at)
			m.external = "original-task"
			x := SubmissionObservation{ID: kernel.NewID(), WorkspaceID: m.attempt.WorkspaceID, AttemptID: m.attempt.ID, State: "accepted", ExternalID: "original-task", ObservedAt: at}
			if e := ObserveSubmissionTx(ctx, m, x); e != nil {
				t.Fatal(e)
			}
			x.ID = kernel.NewID()
			x.State = "unknown"
			if e := ObserveSubmissionTx(ctx, m, x); e != nil {
				t.Fatal(e)
			}
			x.ID = kernel.NewID()
			x.State = state
			if e := ObserveSubmissionTx(ctx, m, x); e != nil {
				t.Fatal("known task terminal query could not resolve uncertainty", e)
			}
		})
	}
}

func TestSubmissionCannotClaimAnotherExternalIdentity(t *testing.T) {
	m, ctx, at := submissionFixture(t)
	_, _ = BeginSubmissionTx(ctx, m, m.attempt.WorkspaceID, m.attempt.ID, at)
	m.external = "provider-original"
	x := SubmissionObservation{ID: kernel.NewID(), WorkspaceID: m.attempt.WorkspaceID, AttemptID: m.attempt.ID, State: "accepted", ExternalID: "provider-other", ObservedAt: at}
	if e := ObserveSubmissionTx(ctx, m, x); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("accepted wrong external identity", e)
	}
}

func TestSubmissionHistoricalExternalIdentityNeverReceivesFreshPostPermit(t *testing.T) {
	m, ctx, at := submissionFixture(t)
	m.external = "historical-task"
	if ok, e := BeginSubmissionTx(ctx, m, m.attempt.WorkspaceID, m.attempt.ID, at); e != nil || ok {
		t.Fatal("legacy known task authorized another POST", ok, e)
	}
	x := SubmissionObservation{ID: kernel.NewID(), WorkspaceID: m.attempt.WorkspaceID, AttemptID: m.attempt.ID, State: "succeeded", ExternalID: m.external, ObservedAt: at}
	if e := ObserveSubmissionTx(ctx, m, x); e != nil {
		t.Fatal("known historical task could not record a query result", e)
	}
}

func TestSubmissionLateCanonicalIdentityResolvesUnknownDirectly(t *testing.T) {
	m, ctx, at := submissionFixture(t)
	_, _ = BeginSubmissionTx(ctx, m, m.attempt.WorkspaceID, m.attempt.ID, at)
	x := SubmissionObservation{ID: kernel.NewID(), WorkspaceID: m.attempt.WorkspaceID, AttemptID: m.attempt.ID, State: "unknown", ObservedAt: at}
	if e := ObserveSubmissionTx(ctx, m, x); e != nil {
		t.Fatal(e)
	}
	m.external = "late-original-task"
	x.ID = kernel.NewID()
	x.ExternalID = m.external
	x.State = "succeeded"
	if e := ObserveSubmissionTx(ctx, m, x); e != nil {
		t.Fatal("canonical late identity could not resolve unknown", e)
	}
}
