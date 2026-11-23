package monitoring

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

type callMemory struct{ items []ai.Evidence }

func (reader callMemory) AuthorizeCost(context.Context) error { return ErrUnavailable }

func (reader callMemory) ListCallCosts(context.Context, []ai.SubmittedAttemptListItem, string) (map[string]CallListCosts, error) {
	return nil, ErrUnavailable
}

func (reader callMemory) PeriodCosts(context.Context, CostPeriodFilter, []TaskCreationWindow) (CostPeriod, error) {
	return CostPeriod{}, ErrUnavailable
}

func (reader callMemory) ListSubmittedAttempts(context.Context, ai.SubmittedAttemptFilter, *ai.AttemptListPosition, int) ([]ai.SubmittedAttemptListItem, error) {
	return nil, nil
}

func (reader callMemory) RelatedTask(context.Context, string, string) (string, error) {
	return "", nil
}

func (reader callMemory) CallCosts(context.Context, ai.SubmittedAttemptSummary, string, *time.Time, *CostSnapshotRef) (CallCosts, error) {
	return CallCosts{}, ErrUnavailable
}

func (reader callMemory) SubmittedAttempt(context.Context, string, string) (ai.SubmittedAttemptSummary, bool, error) {
	return ai.SubmittedAttemptSummary{}, false, nil
}

func (reader callMemory) AttemptExists(context.Context, string, string) (bool, error) {
	return true, nil
}

func (reader callMemory) AttemptEvidence(context.Context, string, string, int64, int) ([]ai.Evidence, error) {
	return reader.items, nil
}

func (reader callMemory) MetadataCaptureStates(context.Context, string, string, []string) (map[string][]string, error) {
	return nil, nil
}

func TestCallEvidenceRequiresIndependentPermissionOnEveryRead(t *testing.T) {
	allowed := true
	checks := 0
	service := NewCalls(func(ctx context.Context, permission string, callback func(CallReader) error) error {
		checks++
		if permission != permissions.AICallRead {
			t.Fatal("diagnostics inherited task, payload, cost or export permission")
		}
		if !allowed {
			return kernel.ErrForbidden
		}
		return callback(callMemory{items: []ai.Evidence{{ID: kernel.NewID(), Sequence: 1}}})
	}, "")
	workspaceID, attemptID := kernel.NewID(), kernel.NewID()
	page, err := service.ListEvidence(context.Background(), workspaceID, attemptID, 0, 20)
	if err != nil || len(page.Items) != 1 {
		t.Fatal("authorized safe metadata missing", err)
	}
	allowed = false
	page, err = service.ListEvidence(context.Background(), workspaceID, attemptID, 0, 20)
	if !errors.Is(err, kernel.ErrForbidden) || len(page.Items) != 0 || checks != 2 {
		t.Fatal("stale authorization leaked evidence", page, err)
	}
}

func TestCallEvidenceDoesNotReturnDataFromFailedTransaction(t *testing.T) {
	failure := errors.New("synthetic transaction failure")
	service := NewCalls(func(ctx context.Context, permission string, callback func(CallReader) error) error {
		if err := callback(callMemory{items: []ai.Evidence{{ID: kernel.NewID()}}}); err != nil {
			return err
		}
		return failure
	}, "")
	page, err := service.ListEvidence(context.Background(), kernel.NewID(), kernel.NewID(), 0, 20)
	if !errors.Is(err, failure) || len(page.Items) != 0 || page.NextSequence != nil {
		t.Fatal("failed transaction returned evidence", err)
	}
}

func TestCallEvidencePageKeepsOriginalAttemptSequence(t *testing.T) {
	service := NewCalls(func(ctx context.Context, permission string, callback func(CallReader) error) error {
		return callback(callMemory{items: []ai.Evidence{{Sequence: 7}, {Sequence: 8}, {Sequence: 9}}})
	}, "")
	page, err := service.ListEvidence(context.Background(), kernel.NewID(), kernel.NewID(), 6, 2)
	if err != nil || len(page.Items) != 2 || page.Items[0].Sequence != 7 || page.NextSequence == nil || *page.NextSequence != 8 {
		t.Fatal("pagination changed original evidence position", page, err)
	}
	for _, query := range []struct{ after, limit int }{{-1, 20}, {0, 0}, {0, 101}} {
		page, err := service.ListEvidence(context.Background(), kernel.NewID(), kernel.NewID(), int64(query.after), query.limit)
		if !errors.Is(err, kernel.ErrInvalid) || len(page.Items) != 0 {
			t.Fatal("unbounded evidence query accepted", err)
		}
	}
}
