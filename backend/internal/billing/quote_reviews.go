package billing

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

type CurrentQuoteScope struct {
	RequestID, VideoTaskID, Stage, ConfirmationID                    string
	Kind, BudgetID, BudgetRevision, DocumentRevision, DocumentDigest string
}
type QuoteReviewRecord struct {
	QuoteRecord
	CreatedAt time.Time
}
type QuoteReviewStore interface {
	ProjectQuoteRecords(context.Context, string, string) ([]QuoteReviewRecord, error)
}
type QuoteReview struct {
	Unverifiable bool
	Scopes       []QuoteReviewScope
}
type QuoteReviewScope struct {
	CurrentQuoteScope
	QuoteID, ProjectRevision string
	Reasons                  []string
}

// ReviewProjectQuotesTx selects latest by persisted creation time and stable ID,
// before testing expiry. Consumed scopes cannot resurrect older open quotations.
func ReviewProjectQuotesTx(ctx context.Context, store QuoteReviewStore, wid, project string, revision int64, scopes []CurrentQuoteScope, at time.Time) (QuoteReview, error) {
	out := QuoteReview{Scopes: []QuoteReviewScope{}}
	if store == nil || revision < 0 {
		return out, kernel.ErrInvalid
	}
	rows, err := store.ProjectQuoteRecords(ctx, wid, project)
	if err != nil {
		return out, err
	}
	type candidate struct {
		row      QuoteReviewRecord
		revision int64
	}
	latest := map[int]candidate{}
	consumed := map[int]bool{}
	for _, row := range rows {
		var snapshot struct {
			ProjectRef      string `json:"projectRef"`
			ProjectRevision *int64 `json:"projectRevision"`
			ConfirmationID  string `json:"confirmationId"`
		}
		if json.Unmarshal(row.Snapshot, &snapshot) != nil || snapshot.ProjectRef != project || snapshot.ProjectRevision == nil || *snapshot.ProjectRevision < 0 {
			out.Unverifiable = true
			continue
		}
		var scope struct {
			Kind             string `json:"kind"`
			BudgetID         string `json:"budgetId"`
			BudgetRevision   string `json:"budgetRevision"`
			DocumentRevision string `json:"documentRevision"`
			Digest           string `json:"digest"`
		}
		if json.Unmarshal(row.Scope, &scope) != nil {
			out.Unverifiable = true
			continue
		}
		reliable := snapshot.ConfirmationID != "" || (scope.Kind == "marketing_increment" && scope.BudgetID != "" && scope.BudgetRevision != "" && scope.DocumentRevision != "" && scope.Digest != "")
		if !reliable {
			if row.Status == "open" {
				out.Unverifiable = true
			}
			continue
		}
		for i, current := range scopes {
			matches := snapshot.ConfirmationID != "" && snapshot.ConfirmationID == current.ConfirmationID
			if current.Kind == "marketing_increment" {
				matches = scope.Kind == current.Kind && scope.BudgetID == current.BudgetID && scope.BudgetRevision == current.BudgetRevision && scope.DocumentRevision == current.DocumentRevision && scope.Digest == current.DocumentDigest
			}
			if !matches {
				continue
			}
			if row.Status == "confirmed" {
				consumed[i] = true
				continue
			}
			if row.Status != "open" {
				continue
			}
			prior, found := latest[i]
			if !found || row.CreatedAt.After(prior.row.CreatedAt) || (row.CreatedAt.Equal(prior.row.CreatedAt) && row.ID > prior.row.ID) {
				latest[i] = candidate{row, *snapshot.ProjectRevision}
			}
		}
	}
	for i, current := range scopes {
		selected, found := latest[i]
		if !found || consumed[i] {
			continue
		}
		if selected.row.ExpiresAt == nil {
			out.Unverifiable = true
			continue
		}
		reasons := []string{}
		if selected.revision < revision {
			reasons = append(reasons, "project_revision")
		}
		if !at.Before(*selected.row.ExpiresAt) {
			reasons = append(reasons, "expired")
		}
		if len(reasons) == 0 {
			continue
		}
		out.Scopes = append(out.Scopes, QuoteReviewScope{CurrentQuoteScope: current, QuoteID: strings.TrimPrefix(selected.row.Key, "quote:"), ProjectRevision: strconv.FormatInt(selected.revision, 10), Reasons: reasons})
	}
	sort.Slice(out.Scopes, func(i, j int) bool {
		a, b := out.Scopes[i], out.Scopes[j]
		if a.VideoTaskID != b.VideoTaskID {
			return a.VideoTaskID < b.VideoTaskID
		}
		if a.Stage != b.Stage {
			return a.Stage < b.Stage
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.QuoteID < b.QuoteID
	})
	return out, nil
}

// IncrementQuoteScopeTx resolves the existing budget/document identity. A closed
// production line cannot demand a new increment; no new intent is invented.
type IncrementQuoteScopeStore interface {
	ReadMarketingBudget(context.Context, string, string, bool) (MarketingBudget, bool, error)
	GenerationLineClosed(context.Context, string, string, string) (bool, error)
}

func IncrementQuoteScopeTx(ctx context.Context, store IncrementQuoteScopeStore, wid, project, request, task, documentRevision, documentDigest string) (CurrentQuoteScope, bool, error) {
	if store == nil {
		return CurrentQuoteScope{}, false, ErrUnavailable
	}
	if documentRevision == "" || documentDigest == "" {
		return CurrentQuoteScope{}, false, nil
	}
	budget, found, err := store.ReadMarketingBudget(ctx, wid, task, false)
	if err != nil || !found {
		return CurrentQuoteScope{}, false, err
	}
	if budget.ProjectID != project {
		return CurrentQuoteScope{}, false, kernel.ErrConflict
	}
	for _, line := range budget.Lines {
		if line.CapabilityCode != "video.image_to_video" {
			continue
		}
		closed, err := store.GenerationLineClosed(ctx, wid, budget.BaseUnitID, line.Key)
		if err != nil || closed {
			return CurrentQuoteScope{}, false, err
		}
	}
	return CurrentQuoteScope{RequestID: request, VideoTaskID: task, Stage: "production", Kind: "marketing_increment", BudgetID: budget.ID, BudgetRevision: budget.Revision, DocumentRevision: documentRevision, DocumentDigest: documentDigest}, true, nil
}
