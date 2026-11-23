package billing

import (
	"math/big"
	"slices"
	"strconv"

	"dianying.local/backend/internal/kernel"
)

type TaskWaitRemainderLine struct {
	QuoteLineSnapshot
	CloseActionID, PreviousQuantity, RemainingQuantity string
	ReleasedCredits                                    int64
	PreviousLogicalUnitIDs                             []string `json:",omitempty"`
}

const TaskWaitRecoveryQuoteKind = "marketing_wait_recovery"

type taskWaitLineCarry struct {
	Quantity       string   `json:"quantity"`
	LogicalUnitIDs []string `json:"logicalUnitIds"`
}

func taskWaitCarriedQuantity(line QuoteLineSpec, maximum *big.Rat, price *big.Int) (*big.Rat, error) {
	carry := line.TaskWaitCarry
	if carry == nil {
		return new(big.Rat), nil
	}
	used, err := positiveQuantity(carry.Quantity)
	if err != nil || used.Cmp(maximum) >= 0 || roundedCredits(price, used).String() != line.CoveredCredits || len(carry.LogicalUnitIDs) == 0 {
		return nil, kernel.ErrConflict
	}
	for i, id := range carry.LogicalUnitIDs {
		if !quoteIdentity.MatchString(id) || i > 0 && id <= carry.LogicalUnitIDs[i-1] {
			return nil, kernel.ErrConflict
		}
	}
	return used, nil
}

// CumulativeQuoteSpec prices verified pending work within the released range.
// The prior quantity and gross offset preserve cumulative rounding.
func (r TaskWaitRemainderLine) CumulativeQuoteSpec(quantity string) (QuoteLineSpec, error) {
	spec := r.QuoteLineSpec
	cap, err := strconv.ParseInt(r.MaxCredits, 10, 64)
	if err != nil || r.ReleasedCredits <= 0 || r.ReleasedCredits > cap {
		return QuoteLineSpec{}, kernel.ErrConflict
	}
	maximum, err := positiveQuantity(spec.MaxQuantity)
	if err != nil {
		return QuoteLineSpec{}, kernel.ErrConflict
	}
	pending, err := positiveQuantity(quantity)
	if err != nil {
		return QuoteLineSpec{}, err
	}
	price, ok := new(big.Int).SetString(spec.CreditsPerUnit, 10)
	if !ok || price.Sign() <= 0 || !price.IsInt64() {
		return QuoteLineSpec{}, kernel.ErrConflict
	}
	offset := roundedCredits(price, maximum)
	offset.Sub(offset, big.NewInt(r.ReleasedCredits))
	used := new(big.Rat)
	if r.PreviousQuantity == "0" && len(r.PreviousLogicalUnitIDs) == 0 && offset.Sign() == 0 && spec.TaskWaitCarry == nil {
		spec.CoveredCredits = ""
	} else {
		spec.CoveredCredits = offset.String()
		spec.TaskWaitCarry = &taskWaitLineCarry{Quantity: r.PreviousQuantity, LogicalUnitIDs: slices.Clone(r.PreviousLogicalUnitIDs)}
		used, err = taskWaitCarriedQuantity(spec, maximum, price)
		if err != nil {
			return QuoteLineSpec{}, err
		}
	}
	remaining := new(big.Rat).Sub(maximum, used)
	if canonicalQuantity(remaining.FloatString(18)) != r.RemainingQuantity || pending.Cmp(remaining) > 0 {
		return QuoteLineSpec{}, kernel.ErrConflict
	}
	total := new(big.Rat).Add(used, pending)
	spec.Quantity = canonicalQuantity(total.FloatString(18))
	spec.MaxQuantity = spec.Quantity
	return spec, nil
}

// PlanTaskWaitRemainder carries gross consumption across funding boundaries.
// Refunds and releases do not put an already metered item back into scope.
func PlanTaskWaitRemainder(line QuoteLineSnapshot, history []SettlementReceipt, unit, closeID string) (TaskWaitRemainderLine, error) {
	var out TaskWaitRemainderLine
	if !quoteIdentity.MatchString(unit) || !quoteIdentity.MatchString(closeID) {
		return out, kernel.ErrInvalid
	}
	maxQuantity, err := positiveQuantity(line.MaxQuantity)
	if err != nil {
		return out, err
	}
	cap, err := strconv.ParseInt(line.MaxCredits, 10, 64)
	if err != nil || cap <= 0 || line.CoveredCredits != "" && line.TaskWaitCarry == nil {
		return out, kernel.ErrConflict
	}
	price, ok := new(big.Int).SetString(line.CreditsPerUnit, 10)
	if !ok || price.Sign() <= 0 || !price.IsInt64() {
		return out, kernel.ErrConflict
	}
	used, err := taskWaitCarriedQuantity(line.QuoteLineSpec, maxQuantity, price)
	if err != nil {
		return out, kernel.ErrConflict
	}
	carriedGross := roundedCredits(price, used)
	units := map[string]struct{}{}
	if line.TaskWaitCarry != nil {
		for _, id := range line.TaskWaitCarry.LogicalUnitIDs {
			units[id] = struct{}{}
		}
	}
	var gross int64
	var close SettlementReceipt
	for _, r := range history {
		if r.UnitID != unit || r.LineKey != line.Key || r.Charged < 0 || r.Charged > cap-gross || r.WaivedCredits < 0 || r.WaivedCredits > cap-gross-r.Charged {
			return out, kernel.ErrConflict
		}
		gross += r.Charged + r.WaivedCredits
		if r.MeteredQuantity != "" && r.MeteredQuantity != "0" {
			quantity, err := positiveQuantity(r.MeteredQuantity)
			id := r.Fact.LogicalUnitID
			_, alreadyMetered := units[id]
			if err != nil || !quoteIdentity.MatchString(id) || alreadyMetered || r.Fact.Kind != "complete" && r.Fact.Kind != "waive" {
				return out, kernel.ErrConflict
			}
			used.Add(used, quantity)
			units[id] = struct{}{}
		}
		if r.ActionID == closeID {
			close = r
		}
	}
	if close.ActionID == "" {
		return out, kernel.ErrNotFound
	}
	remaining := new(big.Rat).Sub(maxQuantity, used)
	totalGross := roundedCredits(price, used)
	totalGross.Sub(totalGross, carriedGross)
	if close.Fact.Kind != "close" || close.Fact.Reason != "unused" || close.Fact.PolicyVersion != M1SettlementPolicy || close.Fact.ProofID != closeID ||
		close.Released <= 0 || close.Released != cap-gross || totalGross.Cmp(big.NewInt(gross)) != 0 || remaining.Sign() <= 0 {
		return out, kernel.ErrConflict
	}
	ids := make([]string, 0, len(units))
	for id := range units {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return TaskWaitRemainderLine{QuoteLineSnapshot: line, CloseActionID: closeID, PreviousQuantity: canonicalQuantity(used.FloatString(18)),
		RemainingQuantity: canonicalQuantity(remaining.FloatString(18)), ReleasedCredits: close.Released, PreviousLogicalUnitIDs: ids}, nil
}
