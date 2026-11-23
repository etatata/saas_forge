package billing

import (
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"math/big"
	"regexp"
	"sort"
	"strings"
)

// QuoteLineSpec is supplied only from published catalog facts by an authorized
// application use case. Provider prices and model identities do not enter it.
type QuoteLineSpec struct {
	TaskWaitCarry       *taskWaitLineCarry `json:"taskWaitCarry,omitempty"`
	CoveredCredits      string             `json:"coveredCredits,omitempty"`
	Key                 string             `json:"key"`
	CapabilityCode      string             `json:"capabilityCode"`
	CapabilityVersionID string             `json:"capabilityVersionId"`
	CapabilitySpec      json.RawMessage    `json:"capabilitySpec"`
	TierID              string             `json:"tierId"`
	TierVersionID       string             `json:"tierVersionId"`
	TierSpec            json.RawMessage    `json:"tierSpec"`
	PriceVersionID      string             `json:"priceVersionId"`
	Unit                string             `json:"unit"`
	CreditsPerUnit      string             `json:"creditsPerUnit"`
	Quantity            string             `json:"quantity"`
	MaxQuantity         string             `json:"maxQuantity"`
	Scope               json.RawMessage    `json:"scope"`
}
type QuoteLineSnapshot struct {
	QuoteLineSpec
	EstimateCredits string `json:"estimateCredits"`
	MaxCredits      string `json:"maxCredits"`
}
type QuoteCalculation struct {
	Lines                       []QuoteLineSnapshot
	EstimateCredits, MaxCredits int64
}

var quoteQuantity = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,18})?$`)
var quoteCredit = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
var quoteIdentity = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var quoteKey = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:/-]{0,127}$`)

func positiveQuantity(value string) (*big.Rat, error) {
	if !quoteQuantity.MatchString(value) {
		return nil, kernel.ErrInvalid
	}
	n, ok := new(big.Rat).SetString(value)
	if !ok || n.Sign() <= 0 {
		return nil, kernel.ErrInvalid
	}
	return n, nil
}
func quoteObject(value json.RawMessage) (json.RawMessage, error) {
	var object map[string]json.RawMessage
	if len(value) > 65536 || json.Unmarshal(value, &object) != nil || object == nil {
		return nil, kernel.ErrInvalid
	}
	return append(json.RawMessage(nil), value...), nil
}
func roundedCredits(price *big.Int, quantity *big.Rat) *big.Int {
	n := new(big.Rat).Mul(new(big.Rat).SetInt(price), quantity)
	result, remainder := new(big.Int), new(big.Int)
	result.QuoRem(n.Num(), n.Denom(), remainder)
	if remainder.Sign() > 0 {
		result.Add(result, big.NewInt(1))
	}
	return result
}
func canonicalQuantity(value string) string {
	if strings.Contains(value, ".") {
		value = strings.TrimRight(strings.TrimRight(value, "0"), ".")
	}
	return value
}

// CalculateQuote rounds each distinct billing unit upward before summing. It
// uses exact rational arithmetic, freezes caller-owned JSON and canonicalizes
// line order; execution routes and automatic attempts cannot change the quote.
func CalculateQuote(lines []QuoteLineSpec) (QuoteCalculation, error) {
	if len(lines) == 0 || len(lines) > 10000 {
		return QuoteCalculation{}, kernel.ErrInvalid
	}
	result := QuoteCalculation{Lines: make([]QuoteLineSnapshot, 0, len(lines))}
	estimate, totalMax := new(big.Int), new(big.Int)
	seen := map[string]bool{}
	for _, line := range lines {
		if !quoteKey.MatchString(line.Key) || seen[line.Key] || !quoteKey.MatchString(line.CapabilityCode) || !quoteKey.MatchString(line.Unit) {
			return QuoteCalculation{}, kernel.ErrInvalid
		}
		seen[line.Key] = true
		for _, id := range []string{line.CapabilityVersionID, line.TierID, line.TierVersionID, line.PriceVersionID} {
			if !quoteIdentity.MatchString(id) {
				return QuoteCalculation{}, kernel.ErrInvalid
			}
		}
		var err error
		if line.CapabilitySpec, err = quoteObject(line.CapabilitySpec); err != nil {
			return QuoteCalculation{}, err
		}
		if line.TierSpec, err = quoteObject(line.TierSpec); err != nil {
			return QuoteCalculation{}, err
		}
		if len(line.Scope) == 0 {
			line.Scope = json.RawMessage(`{}`)
		}
		if line.Scope, err = quoteObject(line.Scope); err != nil {
			return QuoteCalculation{}, err
		}
		if !quoteCredit.MatchString(line.CreditsPerUnit) {
			return QuoteCalculation{}, kernel.ErrInvalid
		}
		price, ok := new(big.Int).SetString(line.CreditsPerUnit, 10)
		if !ok || !price.IsInt64() {
			return QuoteCalculation{}, kernel.ErrInvalid
		}
		quantity, err := positiveQuantity(line.Quantity)
		if err != nil {
			return QuoteCalculation{}, err
		}
		if line.MaxQuantity == "" {
			line.MaxQuantity = line.Quantity
		}
		maximum, err := positiveQuantity(line.MaxQuantity)
		if err != nil || maximum.Cmp(quantity) < 0 {
			return QuoteCalculation{}, kernel.ErrInvalid
		}
		if line.TaskWaitCarry != nil {
			carried, err := taskWaitCarriedQuantity(line, maximum, price)
			if err != nil || quantity.Cmp(carried) <= 0 {
				return QuoteCalculation{}, kernel.ErrInvalid
			}
			carry := *line.TaskWaitCarry
			carry.LogicalUnitIDs = append([]string(nil), carry.LogicalUnitIDs...)
			line.TaskWaitCarry = &carry
		}
		line.Quantity = canonicalQuantity(line.Quantity)
		line.MaxQuantity = canonicalQuantity(line.MaxQuantity)
		amount, maxAmount := roundedCredits(price, quantity), roundedCredits(price, maximum)
		if line.CoveredCredits != "" {
			offset, ok := new(big.Int).SetString(line.CoveredCredits, 10)
			if !ok || offset.Sign() < 0 || !offset.IsInt64() || offset.String() != line.CoveredCredits || offset.Cmp(maxAmount) >= 0 {
				return QuoteCalculation{}, kernel.ErrInvalid
			}
			amount.Sub(amount, offset)
			if amount.Sign() < 0 {
				amount.SetInt64(0)
			}
			maxAmount.Sub(maxAmount, offset)
		}

		estimate.Add(estimate, amount)
		totalMax.Add(totalMax, maxAmount)
		if !estimate.IsInt64() || !totalMax.IsInt64() {
			return QuoteCalculation{}, kernel.ErrInvalid
		}
		result.Lines = append(result.Lines, QuoteLineSnapshot{QuoteLineSpec: line, EstimateCredits: amount.String(), MaxCredits: maxAmount.String()})
	}
	sort.Slice(result.Lines, func(i, j int) bool { return result.Lines[i].Key < result.Lines[j].Key })
	result.EstimateCredits = estimate.Int64()
	result.MaxCredits = totalMax.Int64()
	return result, nil
}

// frozenQuoteMaximum validates stored terms without consulting today's catalog.
// Legacy amount-only rows are preserved for audit but cannot be consumed.
func frozenQuoteMaximum(raw []byte) (int64, error) {
	var terms struct {
		EstimateCredits int64               `json:"estimateCredits"`
		MaxCredits      int64               `json:"maxCredits"`
		Lines           []QuoteLineSnapshot `json:"lines"`
	}
	if json.Unmarshal(raw, &terms) != nil {
		return 0, kernel.ErrConflict
	}
	specs := make([]QuoteLineSpec, 0, len(terms.Lines))
	for _, line := range terms.Lines {
		specs = append(specs, line.QuoteLineSpec)
	}
	result, err := CalculateQuote(specs)
	if err != nil || result.EstimateCredits != terms.EstimateCredits || result.MaxCredits != terms.MaxCredits {
		return 0, kernel.ErrConflict
	}
	amounts := map[string]QuoteLineSnapshot{}
	for _, line := range result.Lines {
		amounts[line.Key] = line
	}
	for _, line := range terms.Lines {
		expected := amounts[line.Key]
		if line.EstimateCredits != expected.EstimateCredits || line.MaxCredits != expected.MaxCredits {
			return 0, kernel.ErrConflict
		}
	}
	return result.MaxCredits, nil
}
