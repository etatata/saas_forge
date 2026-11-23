package ops

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops/permissions"
)

type creditQueryMemory struct {
	rows []CreditReceipt
	free map[string]string
}

func (m *creditQueryMemory) RequireCreditWorkspace(context.Context, string) error { return nil }
func (m *creditQueryMemory) CreditHistory(_ context.Context, wid string, after *CreditPosition, limit int, sources bool) ([]CreditReceipt, error) {
	out := []CreditReceipt{}
	for _, r := range m.rows {
		if r.Request.Input.WorkspaceID != wid || (sources && r.Request.Input.Credits[0] == '-') {
			continue
		}
		if after != nil && (!r.Request.CreatedAt.Before(after.CreatedAt) && !(r.Request.CreatedAt.Equal(after.CreatedAt) && r.Request.ID < after.ID)) {
			continue
		}
		out = append(out, r)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}
func (m *creditQueryMemory) CreditSourceAvailable(_ context.Context, wid string, r CreditReceipt) (string, error) {
	return m.free[r.Posting.LotID], nil
}

func TestCreditQueriesKeepCursorScopedAndSourcesUseCurrentAvailability(t *testing.T) {
	ctx := context.Background()
	wid := "00000000-0000-0000-0000-000000000001"
	actor := "00000000-0000-0000-0000-000000000002"
	at := time.Date(2026, 11, 14, 4, 0, 0, 0, time.UTC)
	positive := CreditReceipt{Request: CreditRequest{ID: "00000000-0000-0000-0000-000000000004", CreatedAt: at, Input: CreditInput{WorkspaceID: wid, Kind: "trial", Credits: "300"}}, Posting: CreditPosting{LotID: "00000000-0000-0000-0000-000000000005"}}
	debit := positive
	debit.Request.ID = "00000000-0000-0000-0000-000000000006"
	debit.Request.Input.Credits = "-60"
	debit.Request.Input.Kind = "adjustment"
	m := &creditQueryMemory{rows: []CreditReceipt{debit, positive}, free: map[string]string{positive.Posting.LotID: "240"}}
	permitted := true
	within := func(ctx context.Context, p string, fn func(CreditReader) error) error {
		if p != permissions.CreditsRead {
			t.Fatal(p)
		}
		if !permitted {
			return kernel.ErrForbidden
		}
		return fn(m)
	}
	q := NewCreditQueries(within, actor, func() time.Time { return at })
	page, err := q.ListHistory(ctx, wid, "", 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].Request.Input.Credits != "-60" || page.PageInfo.NextCursor == nil {
		t.Fatal(page, err)
	}
	cursor := *page.PageInfo.NextCursor
	next, err := q.ListHistory(ctx, wid, cursor, 1)
	if err != nil || len(next.Items) != 1 || next.Items[0].Request.ID != positive.Request.ID || next.PageInfo.NextCursor != nil {
		t.Fatal(next, err)
	}
	if _, err := q.ListHistory(ctx, "00000000-0000-0000-0000-000000000099", cursor, 1); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("cross-space cursor", err)
	}
	if _, err := NewCreditQueries(within, "00000000-0000-0000-0000-000000000099", nil).ListHistory(ctx, wid, cursor, 1); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("cross-actor cursor", err)
	}
	if _, err := q.ListSources(ctx, wid, cursor, 1); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("history cursor accepted for source", err)
	}
	sources, err := q.ListSources(ctx, wid, "", 20)
	if err != nil || len(sources.Items) != 1 || sources.Items[0].AvailableCredits != "240" || sources.ReadAt != at {
		t.Fatal(sources, err)
	}
	permitted = false
	if _, err := q.ListHistory(ctx, wid, cursor, 1); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatal("cursor bypassed withdrawn permission", err)
	}
}
