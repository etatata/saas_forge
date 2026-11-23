package billing

import (
	"math"
	"math/big"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"dianying.local/backend/internal/kernel"
)

// Monetary values are original-currency decimals, never Credits or floats.
// Nil Actual is unknown; an explicit zero requires affirmative free evidence.
type CostObservation struct {
	Currency, State, Unit, PriceRef, EvidenceID, SourceRef string
	Estimate, Actual, Quantity                             *string
	FreeConfirmed                                          bool
	FX                                                     *CostFX
	OccurredAt                                             time.Time
}
type CostFX struct {
	RateCNY, SourceRef, EvidenceID string
	OccurredAt                     time.Time
}
type CostRevision struct {
	CostObservation
	Revision              int64
	Kind, ReasonCode      string
	PreviousCurrency      string
	PreviousActual, Delta *string
}
type CostShare struct {
	UnitID, TaskID, Amount string
}
type CostAllocation struct {
	Version, CostRevision int64
	Currency, Unallocated string
	Shares                []CostShare
}

var costToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
var costCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

func ValidCostPolicyRef(ref string) bool { return costToken.MatchString(ref) }

func costDecimal(raw string) (*big.Rat, error) {
	if !quoteQuantity.MatchString(raw) {
		return nil, kernel.ErrInvalid
	}
	n, ok := new(big.Rat).SetString(raw)
	if !ok || n.Sign() < 0 {
		return nil, kernel.ErrInvalid
	}
	return n, nil
}
func costString(n *big.Rat) string { return canonicalQuantity(n.FloatString(18)) }
func costPointer(s string) *string { return &s }
func canonicalCostObservation(in CostObservation) (CostObservation, error) {
	if !costCurrency.MatchString(in.Currency) || !costToken.MatchString(in.Unit) ||
		!quoteIdentity.MatchString(in.EvidenceID) || !costToken.MatchString(in.SourceRef) ||
		(in.PriceRef != "" && !costToken.MatchString(in.PriceRef)) || in.OccurredAt.IsZero() {
		return CostObservation{}, kernel.ErrInvalid
	}
	switch in.State {
	case "unknown":
		if in.Actual != nil || in.FreeConfirmed {
			return CostObservation{}, kernel.ErrInvalid
		}
	case "provider_reported", "reconciled":
		if in.Actual == nil {
			return CostObservation{}, kernel.ErrInvalid
		}
	default:
		return CostObservation{}, kernel.ErrInvalid
	}
	for _, value := range []**string{&in.Estimate, &in.Actual, &in.Quantity} {
		if *value == nil {
			continue
		}
		n, err := costDecimal(**value)
		if err != nil {
			return CostObservation{}, err
		}
		*value = costPointer(costString(n))
	}
	if in.Actual != nil && ((*in.Actual == "0") != in.FreeConfirmed) {
		return CostObservation{}, kernel.ErrInvalid
	}
	if in.FX != nil {
		fx := *in.FX
		n, err := costDecimal(fx.RateCNY)
		if err != nil || n.Sign() <= 0 || !costToken.MatchString(fx.SourceRef) || !quoteIdentity.MatchString(fx.EvidenceID) || fx.OccurredAt.IsZero() || (in.Currency == "CNY" && n.Cmp(big.NewRat(1, 1)) != 0) {
			return CostObservation{}, kernel.ErrInvalid
		}
		fx.RateCNY = costString(n)
		fx.OccurredAt = fx.OccurredAt.UTC().Truncate(time.Microsecond)
		in.FX = &fx
	}
	in.OccurredAt = in.OccurredAt.UTC().Truncate(time.Microsecond)
	return in, nil
}

// PlanCostRevision never changes history. The caller locks the stable event and
// checks its frozen expected revision before persisting a new fact and head.
func PlanCostRevision(history []CostRevision, input CostObservation, kind, reason string) (CostRevision, error) {
	in, err := canonicalCostObservation(input)
	if err != nil {
		return CostRevision{}, err
	}
	if (kind != "observation" && kind != "adjustment") ||
		(kind == "observation" && reason != "") ||
		(kind == "adjustment" && reason != "invoice_correction" && reason != "provider_correction" && reason != "finance_correction") {
		return CostRevision{}, kernel.ErrInvalid
	}
	var last *CostRevision
	for n := range history {
		r := &history[n]
		if r.Revision < 1 || (last != nil && r.Revision <= last.Revision) {
			return CostRevision{}, kernel.ErrConflict
		}
		if r.EvidenceID == in.EvidenceID {
			if r.Kind != kind || r.ReasonCode != reason || !reflect.DeepEqual(r.CostObservation, in) {
				return CostRevision{}, kernel.ErrConflict
			}
			return cloneCostRevision(*r), nil
		}
		last = r
	}
	out := CostRevision{CostObservation: in, Revision: 1, Kind: kind, ReasonCode: reason}
	if last == nil {
		if kind != "observation" {
			return CostRevision{}, kernel.ErrConflict
		}
		return out, nil
	}
	if last.Revision == math.MaxInt64 {
		return CostRevision{}, kernel.ErrConflict
	}
	out.Revision = last.Revision + 1
	if last.Actual == nil {
		if kind != "observation" {
			return CostRevision{}, kernel.ErrConflict
		}
		return out, nil
	}
	if in.Actual == nil {
		return CostRevision{}, kernel.ErrConflict
	}
	changed := last.Currency != in.Currency || *last.Actual != *in.Actual
	if (changed && kind != "adjustment") || (!changed && kind == "adjustment") ||
		(!changed && last.State == "reconciled" && in.State != "reconciled") {
		return CostRevision{}, kernel.ErrConflict
	}
	if changed {
		out.PreviousActual = costPointer(*last.Actual)
		out.PreviousCurrency = last.Currency
		if last.Currency == in.Currency {
			before, err := costDecimal(*last.Actual)
			if err != nil {
				return CostRevision{}, kernel.ErrConflict
			}
			after, _ := costDecimal(*in.Actual)
			out.Delta = costPointer(costString(new(big.Rat).Sub(after, before)))
		}
	}
	return out, nil
}
func cloneCostRevision(r CostRevision) CostRevision {
	r.CostObservation, _ = canonicalCostObservation(r.CostObservation)
	if r.PreviousActual != nil {
		r.PreviousActual = costPointer(*r.PreviousActual)
	}
	if r.Delta != nil {
		r.Delta = costPointer(*r.Delta)
	}
	return r
}

// PlanCostAllocation records exact shares of one known source revision. A new
// cost revision needs an explicit new allocation; old shares are never scaled.
func PlanCostAllocation(cost CostRevision, previous int64, input []CostShare, remainder string) (CostAllocation, error) {
	out := CostAllocation{}
	if cost.Revision < 1 || cost.Actual == nil || previous < 0 || previous == math.MaxInt64 || len(input) > 10000 || !costCurrency.MatchString(cost.Currency) {
		return out, kernel.ErrInvalid
	}
	total, err := costDecimal(*cost.Actual)
	if err != nil {
		return out, err
	}
	unallocated, err := costDecimal(remainder)
	if err != nil {
		return out, err
	}
	out = CostAllocation{Version: previous + 1, CostRevision: cost.Revision, Currency: cost.Currency, Unallocated: costString(unallocated), Shares: slices.Clone(input)}
	sum := new(big.Rat).Set(unallocated)
	seen := map[string]bool{}
	for n := range out.Shares {
		share := &out.Shares[n]
		key := share.UnitID + ":" + share.TaskID
		amount, err := costDecimal(share.Amount)
		if err != nil || !quoteIdentity.MatchString(share.UnitID) || !quoteIdentity.MatchString(share.TaskID) || seen[key] {
			return CostAllocation{}, kernel.ErrInvalid
		}
		seen[key] = true
		share.Amount = costString(amount)
		sum.Add(sum, amount)
	}
	if sum.Cmp(total) != 0 {
		return CostAllocation{}, kernel.ErrInvalid
	}
	slices.SortFunc(out.Shares, func(a, b CostShare) int { return strings.Compare(a.UnitID+":"+a.TaskID, b.UnitID+":"+b.TaskID) })
	return out, nil
}
