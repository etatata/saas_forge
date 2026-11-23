package creation

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

type localFailureMemory struct {
	request       string
	stored        *LocalExecutionFailure
	writes, locks int
	writeError    error
	now           time.Time
}

func (m *localFailureMemory) DBNow(context.Context) (time.Time, error) { return m.now, nil }

func (m *localFailureMemory) LockExecutionTask(context.Context, string, string) (string, error) {
	m.locks++
	return m.request, nil
}
func (m *localFailureMemory) FindLocalFailure(context.Context, string, string) (LocalExecutionFailure, bool, error) {
	if m.stored == nil {
		return LocalExecutionFailure{}, false, nil
	}
	return *m.stored, true, nil
}
func (m *localFailureMemory) InsertLocalFailure(_ context.Context, _ string, in LocalExecutionFailure) error {
	m.writes++
	if m.writeError != nil {
		return m.writeError
	}
	m.stored = &in
	return nil
}
func localFailureInput() LocalFailureInput {
	at := time.Date(2026, 11, 12, 0, 0, 0, 123456789, time.UTC)
	return LocalFailureInput{LocalFailureIdentity: LocalFailureIdentity{TaskID: kernel.NewID(), RequestID: kernel.NewID(), RunID: kernel.NewID(), JobID: kernel.NewID(), ResultID: kernel.NewID(), Fence: 1, ReasonCode: "EXECUTION_INPUT_INVALID"}, OccurredAt: at}
}
func TestLocalFailureRejectsInvalidIdentityReasonAndTimeBeforeWrites(t *testing.T) {
	for _, kind := range []string{"reason", "time", "fence", "result", "request_mismatch"} {
		t.Run(kind, func(t *testing.T) {
			in := localFailureInput()
			m := &localFailureMemory{request: in.RequestID, now: in.OccurredAt.Add(time.Second)}
			want := kernel.ErrInvalid
			switch kind {
			case "reason":
				in.ReasonCode = "raw private error"
			case "time":
				m.now = in.OccurredAt.Add(-time.Second)
			case "fence":
				in.Fence = 0
			case "result":
				in.ResultID = "not-a-result"
			case "request_mismatch":
				m.request = kernel.NewID()
				want = kernel.ErrConflict
			}
			if err := New(nil, nil).RecordLocalFailureTx(context.Background(), m, kernel.NewID(), in); !errors.Is(err, want) || m.writes != 0 {
				t.Fatal("invalid failure was stored", err, m.writes)
			}
		})
	}
}
func TestLocalFailurePreservesOriginalReceiptAndPropagatesWriteError(t *testing.T) {
	in := localFailureInput()
	m := &localFailureMemory{request: in.RequestID, now: in.OccurredAt.Add(time.Second)}
	s := New(nil, nil)
	wid := kernel.NewID()
	ctx := context.Background()
	if err := s.RecordLocalFailureTx(ctx, m, wid, in); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordLocalFailureTx(ctx, m, wid, in); err != nil || m.writes != 1 || m.locks != 1 {
		t.Fatal("same failure did not replay at stored precision", err, m.writes, m.locks)
	}
	in.ReasonCode = "EXECUTION_POLICY_BLOCKED"
	if err := s.RecordLocalFailureTx(ctx, m, wid, in); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("failure cause changed", err)
	}
	m.stored = nil
	m.writeError = errors.New("synthetic event write error")
	if err := s.RecordLocalFailureTx(ctx, m, wid, in); !errors.Is(err, m.writeError) {
		t.Fatal("event failure hidden", err)
	}
}
