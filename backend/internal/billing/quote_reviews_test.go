package billing

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

type quoteReviewMemory struct {
	rows []QuoteReviewRecord
	err  error
}

func (m quoteReviewMemory) ProjectQuoteRecords(context.Context, string, string) ([]QuoteReviewRecord, error) {
	return m.rows, m.err
}

func TestProjectQuoteReviewKeepsEachCurrentScopeAndNeverFallsBackOnExpiry(t *testing.T) {
	at := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	future, past := at.Add(time.Minute), at.Add(-time.Minute)
	record := func(id, intent string, revision int64, created time.Time, expiry *time.Time, status string) QuoteReviewRecord {
		snapshot, _ := json.Marshal(map[string]any{"projectRef": "project", "projectRevision": revision, "confirmationId": intent})
		return QuoteReviewRecord{QuoteRecord: QuoteRecord{ID: id, Key: "quote:" + id, WorkspaceID: "workspace", Snapshot: snapshot, Scope: json.RawMessage(`{}`), ExpiresAt: expiry, Status: status}, CreatedAt: created}
	}
	current := []CurrentQuoteScope{
		{RequestID: "request-a", VideoTaskID: "a", Stage: "script", Kind: "stage", ConfirmationID: "intent-a"},
		{RequestID: "request-b", VideoTaskID: "b", Stage: "script", Kind: "stage", ConfirmationID: "intent-b"},
		{RequestID: "request-c", VideoTaskID: "c", Stage: "script", Kind: "stage", ConfirmationID: "intent-c"},
		{RequestID: "no-quote", VideoTaskID: "d", Stage: "script", Kind: "stage", ConfirmationID: "intent-d"},
	}
	rows := []QuoteReviewRecord{
		record("a-old", "intent-a", 1, at.Add(-time.Hour), &future, "open"),
		record("a-latest", "intent-a", 2, at, &past, "open"),
		record("b-latest", "intent-b", 1, at, &past, "open"),
		record("c-open", "intent-c", 1, at, &future, "open"),
		record("c-consumed", "intent-c", 1, at.Add(-time.Minute), &past, "confirmed"),
		record("superseded", "old-intent", 0, at, &future, "open"),
	}
	got, err := ReviewProjectQuotesTx(context.Background(), quoteReviewMemory{rows: rows}, "workspace", "project", 2, current, at)
	if err != nil || got.Unverifiable || len(got.Scopes) != 2 {
		t.Fatalf("review=%+v err=%v", got, err)
	}
	if got.Scopes[0].QuoteID != "a-latest" || got.Scopes[0].ProjectRevision != "2" || !reflect.DeepEqual(got.Scopes[0].Reasons, []string{"expired"}) {
		t.Fatalf("latest expired quote fell back: %+v", got.Scopes[0])
	}
	if got.Scopes[1].QuoteID != "b-latest" || !reflect.DeepEqual(got.Scopes[1].Reasons, []string{"project_revision", "expired"}) {
		t.Fatalf("one fresh scope concealed another: %+v", got.Scopes[1])
	}
	// A matching re-quote fixes only A; another request stays stale.
	rows = append(rows, record("a-new", "intent-a", 2, at.Add(time.Second), &future, "open"))
	got, err = ReviewProjectQuotesTx(context.Background(), quoteReviewMemory{rows: rows}, "workspace", "project", 2, current, at)
	if err != nil || len(got.Scopes) != 1 || got.Scopes[0].VideoTaskID != "b" {
		t.Fatalf("requote lost another scope: %+v %v", got, err)
	}
}

func TestProjectQuoteReviewSeparatesIncrementVersionsLegacyAndReadFailure(t *testing.T) {
	at := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	expiry := at.Add(time.Minute)
	row := QuoteReviewRecord{QuoteRecord: QuoteRecord{ID: "increment", Key: "quote:increment", Status: "open", ExpiresAt: &expiry, Snapshot: json.RawMessage(`{"projectRef":"project","projectRevision":1}`), Scope: json.RawMessage(`{"kind":"marketing_increment","budgetId":"budget","budgetRevision":"2","documentRevision":"3","digest":"digest"}`)}, CreatedAt: at}
	current := []CurrentQuoteScope{{RequestID: "request", VideoTaskID: "task", Stage: "production", Kind: "marketing_increment", BudgetID: "budget", BudgetRevision: "2", DocumentRevision: "3", DocumentDigest: "digest"}}
	got, err := ReviewProjectQuotesTx(context.Background(), quoteReviewMemory{rows: []QuoteReviewRecord{row}}, "workspace", "project", 2, current, at)
	if err != nil || got.Unverifiable || len(got.Scopes) != 1 || !reflect.DeepEqual(got.Scopes[0].Reasons, []string{"project_revision"}) {
		t.Fatalf("increment=%+v %v", got, err)
	}
	current[0].DocumentRevision = "4"
	legacy := row
	legacy.ID = "legacy"
	legacy.Scope = json.RawMessage(`{}`)
	got, err = ReviewProjectQuotesTx(context.Background(), quoteReviewMemory{rows: []QuoteReviewRecord{row, legacy}}, "workspace", "project", 2, current, at)
	if err != nil || !got.Unverifiable || len(got.Scopes) != 0 {
		t.Fatalf("replaced increment/legacy guessed current: %+v %v", got, err)
	}
	failure := errors.New("quote query unavailable")
	if _, err = ReviewProjectQuotesTx(context.Background(), quoteReviewMemory{err: failure}, "workspace", "project", 2, current, at); !errors.Is(err, failure) {
		t.Fatalf("read failure reported checked: %v", err)
	}
}
