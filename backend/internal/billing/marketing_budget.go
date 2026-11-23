package billing

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

var ErrAdditionalQuoteRequired = errors.New("additional quote required")

// MarketingCoverage compares capacity with the frozen per-unit price, so only
// uncovered Credits enter a new quote. Combined is the next full capacity.
type MarketingCoverage struct {
	Additional        []QuoteLineSpec
	Combined          []QuoteLineSnapshot
	AdditionalCredits int64
}

func PlanMarketingCoverage(covered []QuoteLineSnapshot, requested []QuoteLineSpec) (MarketingCoverage, error) {
	out := MarketingCoverage{Additional: []QuoteLineSpec{}}
	old := map[string]QuoteLineSnapshot{}
	for _, l := range covered {
		if _, ok := old[l.Key]; ok {
			return out, kernel.ErrConflict
		}
		old[l.Key] = l
	}
	specs := []QuoteLineSpec{}
	seen := map[string]bool{}
	for _, line := range requested {
		if seen[line.Key] {
			return out, kernel.ErrInvalid
		}
		seen[line.Key] = true
		if prior, ok := old[line.Key]; ok {
			if line.TierID != prior.TierID || line.Unit != prior.Unit || line.CapabilityCode != prior.CapabilityCode {
				return out, kernel.ErrConflict
			}
			// Existing tier publication changes cannot reprice a previously confirmed scope.
			quantity, maximum := line.Quantity, line.MaxQuantity
			if maximum == "" {
				maximum = quantity
			}
			line = prior.QuoteLineSpec
			line.Quantity = quantity
			line.MaxQuantity = maximum
			line.CoveredCredits = ""
			calc, e := CalculateQuote([]QuoteLineSpec{line})
			if e != nil {
				return out, e
			}
			need := calc.Lines[0]
			before, e := strconv.ParseInt(prior.MaxCredits, 10, 64)
			if e != nil {
				return out, kernel.ErrConflict
			}
			after, _ := strconv.ParseInt(need.MaxCredits, 10, 64)
			if after > before {
				increment := line
				increment.CoveredCredits = prior.MaxCredits
				out.Additional = append(out.Additional, increment)
				specs = append(specs, line)
			} else {
				line = prior.QuoteLineSpec
				line.CoveredCredits = ""
				specs = append(specs, line)
			}
		} else {
			if line.CoveredCredits != "" {
				return out, kernel.ErrInvalid
			}
			specs = append(specs, line)
			out.Additional = append(out.Additional, line)
		}
	}
	for key, prior := range old {
		if !seen[key] {
			line := prior.QuoteLineSpec
			line.CoveredCredits = ""
			specs = append(specs, line)
		}
	}
	full, e := CalculateQuote(specs)
	if e != nil {
		return out, e
	}
	out.Combined = full.Lines
	if len(out.Additional) > 0 {
		extra, e := CalculateQuote(out.Additional)
		if e != nil {
			return out, e
		}
		out.AdditionalCredits = extra.MaxCredits
	}
	return out, nil
}

type MarketingBudget struct {
	ID                string              `json:"id"`
	WorkspaceID       string              `json:"workspaceId"`
	ProjectID         string              `json:"projectId"`
	VideoTaskID       string              `json:"videoTaskId"`
	BaseUnitID        string              `json:"baseUnitId"`
	SourceRevision    string              `json:"sourceRevision"`
	SourceDigest      string              `json:"sourceDigest"`
	SourceScope       json.RawMessage     `json:"sourceScope,omitempty"`
	Revision          string              `json:"revision"`
	MaxCredits        string              `json:"maxCredits"`
	Lines             []QuoteLineSnapshot `json:"lines"`
	ParameterSnapshot json.RawMessage     `json:"parameterSnapshot"`
	CreatedAt         time.Time           `json:"createdAt"`
}
type MarketingBudgetStore interface {
	Store
	ReadMarketingBudget(context.Context, string, string, bool) (MarketingBudget, bool, error)
	InsertMarketingBudget(context.Context, MarketingBudget) error
	UpdateMarketingBudget(context.Context, MarketingBudget, string) error
	InsertBudgetGrant(context.Context, string, string, string) error
	HasBudgetGrant(context.Context, string, string, string) (bool, error)
}

func (s *Service) AttachMarketingBudgetTx(ctx context.Context, store MarketingBudgetStore, wid, project, task, sourceRevision, sourceDigest, quoteID string) (MarketingBudget, error) {
	if !quoteIdentity.MatchString(project) || !quoteIdentity.MatchString(task) || sourceRevision == "" || len(sourceDigest) != 64 {
		return MarketingBudget{}, kernel.ErrInvalid
	}
	row, e := store.ReadQuote(ctx, wid, quoteID, true)
	if e != nil {
		return MarketingBudget{}, e
	}
	if row.Status != "confirmed" {
		return MarketingBudget{}, kernel.ErrConflict
	}
	var frozen struct {
		ProjectRef        string              `json:"projectRef"`
		Lines             []QuoteLineSnapshot `json:"lines"`
		ParameterSnapshot json.RawMessage     `json:"parameterSnapshot"`
	}
	if json.Unmarshal(row.Snapshot, &frozen) != nil || frozen.ProjectRef != project || len(frozen.ParameterSnapshot) == 0 {
		return MarketingBudget{}, kernel.ErrConflict
	}
	maximum, e := frozenQuoteMaximum(row.Snapshot)
	if e != nil {
		return MarketingBudget{}, e
	}
	existing, found, e := store.ReadMarketingBudget(ctx, wid, task, true)
	if e != nil {
		return existing, e
	}
	if found {
		if existing.BaseUnitID != row.ID || existing.SourceRevision != sourceRevision || existing.SourceDigest != sourceDigest {
			return MarketingBudget{}, kernel.ErrConflict
		}
		return existing, nil
	}
	out := MarketingBudget{ID: kernel.NewID(), WorkspaceID: wid, ProjectID: project, VideoTaskID: task, BaseUnitID: row.ID, SourceRevision: sourceRevision, SourceDigest: sourceDigest, SourceScope: append(json.RawMessage(nil), row.Scope...), Revision: "1", MaxCredits: strconv.FormatInt(maximum, 10), Lines: frozen.Lines, ParameterSnapshot: append(json.RawMessage(nil), frozen.ParameterSnapshot...), CreatedAt: s.now().UTC().Truncate(time.Microsecond)}
	if e = store.InsertMarketingBudget(ctx, out); e != nil {
		return MarketingBudget{}, e
	}
	if e = store.InsertBudgetGrant(ctx, wid, out.ID, row.ID); e != nil {
		return MarketingBudget{}, e
	}
	return out, nil
}
func (s *Service) AddMarketingGrantTx(ctx context.Context, store MarketingBudgetStore, budget MarketingBudget, quoteID string, plan MarketingCoverage) (MarketingBudget, error) {
	row, e := store.ReadQuote(ctx, budget.WorkspaceID, quoteID, true)
	if e != nil {
		return MarketingBudget{}, e
	}
	if row.Status != "confirmed" {
		return MarketingBudget{}, kernel.ErrConflict
	}
	has, e := store.HasBudgetGrant(ctx, budget.WorkspaceID, budget.ID, row.ID)
	if e != nil {
		return MarketingBudget{}, e
	}
	if has {
		return budget, nil
	}
	amount, e := frozenQuoteMaximum(row.Snapshot)
	if e != nil || amount != plan.AdditionalCredits {
		return MarketingBudget{}, kernel.ErrConflict
	}
	var frozen struct {
		Lines []QuoteLineSnapshot `json:"lines"`
	}
	if json.Unmarshal(row.Snapshot, &frozen) != nil {
		return MarketingBudget{}, kernel.ErrConflict
	}
	expected, e := CalculateQuote(plan.Additional)
	if e != nil {
		return MarketingBudget{}, e
	}
	a, _ := json.Marshal(expected.Lines)
	b, _ := json.Marshal(frozen.Lines)
	if string(a) != string(b) {
		return MarketingBudget{}, kernel.ErrConflict
	}
	oldRevision := budget.Revision
	rev, e := strconv.ParseInt(oldRevision, 10, 64)
	if e != nil || rev < 1 || rev >= 9223372036854775806 {
		return MarketingBudget{}, kernel.ErrConflict
	}
	budget.Revision = strconv.FormatInt(rev+1, 10)
	budget.Lines = plan.Combined
	full := []QuoteLineSpec{}
	for _, line := range plan.Combined {
		full = append(full, line.QuoteLineSpec)
	}
	total, e := CalculateQuote(full)
	if e != nil {
		return MarketingBudget{}, e
	}
	budget.MaxCredits = strconv.FormatInt(total.MaxCredits, 10)
	if e = store.UpdateMarketingBudget(ctx, budget, oldRevision); e != nil {
		return MarketingBudget{}, e
	}
	if e = store.InsertBudgetGrant(ctx, budget.WorkspaceID, budget.ID, row.ID); e != nil {
		return MarketingBudget{}, e
	}
	return budget, nil
}
