package workflow

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
)

type submissionMemory struct {
	rows     map[string]Submission
	receipts map[string]Submission
}

func (m *submissionMemory) LockUnit(context.Context, string) error { return nil }
func (m *submissionMemory) FindReceipt(_ context.Context, wid, key string) (Submission, bool, error) {
	v, ok := m.receipts[wid+":"+key]
	return v, ok, nil
}
func (m *submissionMemory) FindSubmission(_ context.Context, wid, unit string) (Submission, bool, error) {
	v, ok := m.rows[wid+":"+unit]
	return v, ok, nil
}
func (m *submissionMemory) InsertSubmission(_ context.Context, wid, _ string, row Submission) error {
	m.rows[wid+":"+row.UnitID] = row
	return nil
}
func (m *submissionMemory) InsertReceipt(_ context.Context, wid, key, id string) error {
	for _, row := range m.rows {
		if row.ID == id {
			m.receipts[wid+":"+key] = row
			return nil
		}
	}
	return kernel.ErrNotFound
}
func TestSubmissionDomainKeepsOneUnitAcrossActionKeys(t *testing.T) {
	m := &submissionMemory{rows: map[string]Submission{}, receipts: map[string]Submission{}}
	ctx := context.Background()
	for _, key := range []string{"first", "second", "first"} {
		if err := SubmitTx(ctx, m, "space", "project", 1, "unit", key); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.rows) != 1 || len(m.receipts) != 2 {
		t.Fatalf("duplicated handoff: rows=%d receipts=%d", len(m.rows), len(m.receipts))
	}
	replay, err := ReplayTx(ctx, m, "space", "project", "unit", "second")
	if err != nil || !replay {
		t.Fatal(replay, err)
	}
	for _, in := range []struct {
		project, unit, key string
		revision           int64
	}{{"other", "unit", "first", 1}, {"project", "other", "first", 1}, {"project", "unit", "third", 2}} {
		if err := SubmitTx(ctx, m, "space", in.project, in.revision, in.unit, in.key); !errors.Is(err, kernel.ErrConflict) {
			t.Fatalf("incompatible handoff: %+v %v", in, err)
		}
	}
	if replay, err := ReplayTx(ctx, m, "other-space", "project", "unit", "first"); err != nil || replay {
		t.Fatal("cross-space receipt", replay, err)
	}
}
func TestSubmissionDomainRejectsInvalidActionBeforeWriting(t *testing.T) {
	for _, in := range []struct {
		wid, project, unit, key string
		revision                int64
	}{{"", "p", "u", "k", 0}, {"w", "", "u", "k", 0}, {"w", "p", "", "k", 0}, {"w", "p", "u", "", 0}, {"w", "p", "u", "k", -1}} {
		m := &submissionMemory{rows: map[string]Submission{}, receipts: map[string]Submission{}}
		if err := SubmitTx(context.Background(), m, in.wid, in.project, in.revision, in.unit, in.key); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatal(err)
		}
		if len(m.rows) != 0 || len(m.receipts) != 0 {
			t.Fatal("invalid action wrote facts")
		}
	}
}
