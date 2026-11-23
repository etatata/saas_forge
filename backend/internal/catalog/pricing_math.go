package catalog

import (
	"dianying.local/backend/internal/catalog/facts"
	"errors"
	"math/big"
	"regexp"

	"dianying.local/backend/internal/identity"
)

var ErrCostUnverified = errors.New("verified unit cost required")
var decimalPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,18})?([eE][+-]?[0-9]{1,2})?$`)

type MarginCheck = facts.MarginCheck

func decimalRat(s string, allowZero bool) (*big.Rat, error) {
	if !decimalPattern.MatchString(s) {
		return nil, identity.ErrInvalid
	}
	n, ok := new(big.Rat).SetString(s)
	if !ok || n.Sign() < 0 || (!allowZero && n.Sign() == 0) || n.Cmp(big.NewRat(1000000000000000, 1)) > 0 {
		return nil, identity.ErrInvalid
	}
	return n, nil
}
func creditRat(s string) (*big.Rat, error) {
	if !revisionPattern.MatchString(s) {
		return nil, identity.ErrInvalid
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || !n.IsInt64() || n.Sign() <= 0 {
		return nil, identity.ErrInvalid
	}
	return new(big.Rat).SetInt(n), nil
}
func ceilRat(n *big.Rat) *big.Int {
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(n.Num(), n.Denom(), r)
	if r.Sign() > 0 {
		q.Add(q, big.NewInt(1))
	}
	return q
}
func marginRats(cost, retry, minimum, credit, credits *big.Rat) (MarginCheck, error) {
	if minimum.Cmp(big.NewRat(1, 1)) >= 0 {
		return MarginCheck{}, identity.ErrInvalid
	}
	adjusted := new(big.Rat).Mul(cost, retry)
	revenue := new(big.Rat).Mul(credit, credits)
	margin := new(big.Rat).Quo(new(big.Rat).Sub(revenue, adjusted), revenue)
	required := new(big.Rat).Mul(new(big.Rat).Sub(big.NewRat(1, 1), minimum), credit)
	suggested := ceilRat(new(big.Rat).Quo(adjusted, required))
	return MarginCheck{CreditsPerUnit: credits.Num().String(), CostPerUnitCNY: cost.FloatString(12), RevenuePerCreditCNY: credit.FloatString(12), MinimumMarginRatio: minimum.FloatString(12), RetryMultiplier: retry.FloatString(12), MarginRatio: margin.FloatString(12), SuggestedCredits: suggested.String(), Passed: margin.Cmp(minimum) >= 0}, nil
}
func calculateTierMargin(cost, retry, minimum, credit, credits string) (MarginCheck, error) {
	if cost == "" {
		return MarginCheck{}, ErrCostUnverified
	}
	c, err := decimalRat(cost, false)
	if err != nil {
		return MarginCheck{}, err
	}
	r, err := decimalRat(retry, false)
	if err != nil {
		return MarginCheck{}, err
	}
	m, err := decimalRat(minimum, true)
	if err != nil {
		return MarginCheck{}, err
	}
	p, err := decimalRat(credit, false)
	if err != nil {
		return MarginCheck{}, err
	}
	n, err := creditRat(credits)
	if err != nil {
		return MarginCheck{}, err
	}
	return marginRats(c, r, m, p, n)
}
func packageNetRat(currency, minor, credits, fx, fee string) (*big.Rat, error) {
	if currency != "CNY" && currency != "USD" {
		return nil, identity.ErrInvalid
	}
	amount, err := creditRat(minor)
	if err != nil {
		return nil, err
	}
	n, err := creditRat(credits)
	if err != nil {
		return nil, err
	}
	rate, err := decimalRat(fx, false)
	if err != nil {
		return nil, err
	}
	if currency == "CNY" && rate.Cmp(big.NewRat(1, 1)) != 0 {
		return nil, identity.ErrInvalid
	}
	fees, err := decimalRat(fee, true)
	if err != nil || fees.Cmp(big.NewRat(1, 1)) >= 0 {
		return nil, identity.ErrInvalid
	}
	amount.Quo(amount, big.NewRat(100, 1))
	amount.Mul(amount, rate)
	amount.Mul(amount, new(big.Rat).Sub(big.NewRat(1, 1), fees))
	return amount.Quo(amount, n), nil
}
func packageNetCreditPrice(currency, minor, credits, fx, fee string) (string, error) {
	n, err := packageNetRat(currency, minor, credits, fx, fee)
	if err != nil {
		return "", err
	}
	return n.FloatString(12), nil
}
