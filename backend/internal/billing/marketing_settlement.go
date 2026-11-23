package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strconv"

	"dianying.local/backend/internal/kernel"
)

// MarketingSettlementGrant identifies a confirmed unit attached to the original
// budget. The billing store reads it under the caller's wallet lock.
type MarketingSettlementGrant struct {
	UnitID, QuoteID string
	Credits         int64
}

// SettlementGrantPosting extends the original one-reservation receipt when a
// completion, closure or return also posts against an incremental reservation.
type SettlementGrantPosting struct {
	UnitID, ReservationID, LedgerID string
	Amount                          int64
}

type creditBand struct{ from, to int64 }

func marketingSettlementBands(lines []QuoteLineSnapshot, combined QuoteLineSnapshot) (QuoteLineSnapshot, []creditBand, error) {
	if len(lines) == 0 || combined.CoveredCredits != "" {
		return combined, nil, kernel.ErrConflict
	}
	bands := make([]creditBand, 0, len(lines))
	var total int64
	for i, line := range lines {
		if !sameMarketingLineSource(line, combined) {
			return combined, nil, kernel.ErrConflict
		}
		if i == 0 && line.CoveredCredits != "" || i > 0 && line.CoveredCredits != strconv.FormatInt(total, 10) {
			return combined, nil, kernel.ErrConflict
		}
		calc, err := CalculateQuote([]QuoteLineSpec{line.QuoteLineSpec})
		if err != nil || calc.MaxCredits <= 0 || calc.MaxCredits > math.MaxInt64-total || calc.Lines[0].MaxCredits != line.MaxCredits {
			return combined, nil, kernel.ErrConflict
		}
		bands = append(bands, creditBand{total, total + calc.MaxCredits})
		total += calc.MaxCredits
	}
	if last := lines[len(lines)-1]; last.MaxQuantity != combined.MaxQuantity || last.Quantity != combined.Quantity || strconv.FormatInt(total, 10) != combined.MaxCredits {
		return combined, nil, kernel.ErrConflict
	}
	return combined, bands, nil
}

func sameMarketingLineSource(a, b QuoteLineSnapshot) bool {
	return a.Key == b.Key && a.CapabilityCode == b.CapabilityCode && a.CapabilityVersionID == b.CapabilityVersionID &&
		a.TierID == b.TierID && a.TierVersionID == b.TierVersionID && a.PriceVersionID == b.PriceVersionID &&
		a.Unit == b.Unit && a.CreditsPerUnit == b.CreditsPerUnit && bytes.Equal(a.CapabilitySpec, b.CapabilitySpec) &&
		bytes.Equal(a.TierSpec, b.TierSpec) && bytes.Equal(a.Scope, b.Scope)
}

func postingAmounts(bands []creditBand, from, to int64) []int64 {
	amounts := make([]int64, len(bands))
	for i, b := range bands {
		amounts[i] = max(0, min(to, b.to)-max(from, b.from))
	}
	return amounts
}

func settlementGross(history []SettlementReceipt) int64 {
	var gross int64
	for _, receipt := range history {
		gross += receipt.Charged + receipt.WaivedCredits
	}
	return gross
}

// marketingSettlementTargets reconstructs only the requested line from the
// original grant and the immutable increments in budget revision order.
func marketingSettlementTargets(ctx context.Context, store SettlementStore, quote QuoteRecord, base QuoteLineSnapshot, reservation Reservation) (QuoteLineSnapshot, []Reservation, []creditBand, error) {
	budget, grants, err := store.ReadMarketingSettlementGrants(ctx, quote.WorkspaceID, quote.ID)
	if err != nil || len(grants) == 0 {
		return base, nil, nil, err
	}
	var combined QuoteLineSnapshot
	for _, l := range budget.Lines {
		if l.Key == base.Key {
			combined = l
		}
	}
	lines := []QuoteLineSnapshot{base}
	targets := []Reservation{reservation}
	var originalTotal int64
	for i, grant := range grants {
		if i == 0 {
			if grant.UnitID != quote.ID || grant.Credits != reservation.Amount {
				return base, nil, nil, kernel.ErrConflict
			}
			originalTotal = grant.Credits
			continue
		}
		q, err := store.ReadQuote(ctx, quote.WorkspaceID, grant.QuoteID, false)
		if err != nil {
			return base, nil, nil, err
		}
		maximum, err := frozenQuoteMaximum(q.Snapshot)
		var scope struct{ Kind, BudgetID, BudgetRevision string }
		if err != nil || q.ID != grant.UnitID || q.Status != "confirmed" || maximum != grant.Credits ||
			grant.Credits <= 0 || grant.Credits > math.MaxInt64-originalTotal || json.Unmarshal(q.Scope, &scope) != nil ||
			scope.Kind != "marketing_increment" || scope.BudgetID != budget.ID || scope.BudgetRevision != strconv.Itoa(i) {
			return base, nil, nil, kernel.ErrConflict
		}
		originalTotal += grant.Credits
		var terms struct{ Lines []QuoteLineSnapshot }
		if json.Unmarshal(q.Snapshot, &terms) != nil {
			return base, nil, nil, kernel.ErrConflict
		}
		for _, l := range terms.Lines {
			if l.Key != base.Key {
				continue
			}
			_, _, r, err := settlementTarget(ctx, store, q.WorkspaceID, grant.QuoteID, base.Key)
			if err != nil {
				return base, nil, nil, err
			}
			if r.Amount != grant.Credits {
				return base, nil, nil, kernel.ErrConflict
			}
			lines = append(lines, l)
			targets = append(targets, r)
		}
	}
	if budget.Revision != strconv.Itoa(len(grants)) || budget.MaxCredits != strconv.FormatInt(originalTotal, 10) {
		return base, nil, nil, kernel.ErrConflict
	}
	combined, bands, err := marketingSettlementBands(lines, combined)
	if err != nil || len(targets) == 1 {
		return base, nil, nil, err
	}
	return combined, targets, bands, nil
}

func directIncrementSettlement(q QuoteRecord) bool {
	var scope struct{ Kind string }
	return json.Unmarshal(q.Scope, &scope) == nil && scope.Kind == "marketing_increment"
}

func (s *Service) postMarketingSettlement(ctx context.Context, store SettlementStore, wid string, out *SettlementReceipt, history []SettlementReceipt, targets []Reservation, bands []creditBand) error {
	key := "settlement:" + out.ActionID
	if out.Returned > 0 {
		return s.returnMarketingSettlement(ctx, store, wid, out, history, targets, key)
	}
	if out.Charged == 0 && out.Released == 0 {
		return nil
	}
	gross := settlementGross(history)
	amount, kind := out.Charged, "generation_settle"
	if out.Released > 0 {
		amount, kind = out.Released, "generation_release"
	}
	var posted int64
	for i, value := range postingAmounts(bands, gross, gross+amount) {
		if value == 0 {
			continue
		}
		r := targets[i]
		postingKey := key
		if i > 0 {
			postingKey += ":" + r.UnitID
		}
		ledger, err := s.postSettlement(ctx, store, wid, r, postingKey, kind, value, out.Fact.ProofID)
		if err != nil {
			return err
		}
		posted += value
		if i > 0 {
			out.GrantPostings = append(out.GrantPostings, SettlementGrantPosting{r.UnitID, r.ID, ledger, value})
		} else if kind == "generation_settle" {
			out.ChargeLedgerID = ledger
		} else {
			out.ReleaseLedgerID = ledger
		}
	}
	if posted != amount {
		return kernel.ErrConflict
	}
	return nil
}

func (s *Service) returnMarketingSettlement(ctx context.Context, store SettlementStore, wid string, out *SettlementReceipt, history []SettlementReceipt, targets []Reservation, key string) error {
	var original SettlementReceipt
	for _, previous := range history {
		if previous.ActionID == out.Fact.OriginalActionID {
			original = previous
			break
		}
	}
	remaining := out.Returned
	sources := make([]SettlementGrantPosting, 0, len(original.GrantPostings)+1)
	if original.ChargeLedgerID != "" {
		sources = append(sources, SettlementGrantPosting{UnitID: original.UnitID, ReservationID: original.ReservationID, LedgerID: original.ChargeLedgerID})
	}
	sources = append(sources, original.GrantPostings...)
	for _, source := range sources {
		if remaining == 0 {
			break
		}
		var r Reservation
		for _, target := range targets {
			if target.UnitID == source.UnitID && target.ID == source.ReservationID {
				r = target
				break
			}
		}
		if r.ID == "" {
			return kernel.ErrConflict
		}
		rows, err := store.ReadSettlementPostings(ctx, wid, source.LedgerID)
		if err != nil {
			return err
		}
		var available int64
		for _, p := range rows {
			available += p.Amount - p.Returned
		}
		value := min(remaining, available)
		if value <= 0 {
			continue
		}
		postingKey := key
		if r.UnitID != out.UnitID {
			postingKey += ":" + r.UnitID
		}
		ledger, err := s.returnSettlement(ctx, store, wid, r, postingKey, source.LedgerID, value)
		if err != nil {
			return err
		}
		if r.UnitID == out.UnitID {
			out.ReturnLedgerID = ledger
		} else {
			out.GrantPostings = append(out.GrantPostings, SettlementGrantPosting{r.UnitID, r.ID, ledger, value})
		}
		remaining -= value
	}
	if remaining != 0 {
		return kernel.ErrConflict
	}
	return nil
}
