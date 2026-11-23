package billing

import (
	"errors"
	"math"
)

var ErrInvalidLedger = errors.New("invalid billing ledger event")

type LedgerEvent struct {
	Kind                                               string
	AvailableDelta, ReservedDelta, RefundReservedDelta int64
	Amount                                             int64
}

type Balance struct{ Available, Reserved, RefundReserved int64 }

func validEvent(e LedgerEvent) bool {
	if e.Amount <= 0 {
		return false
	}
	a, r, f := int64(0), int64(0), int64(0)
	switch e.Kind {
	case "grant", "generation_refund":
		a = e.Amount
	case "adjustment_debit":
		a = -e.Amount
	case "generation_reserve":
		a, r = -e.Amount, e.Amount
	case "generation_release":
		a, r = e.Amount, -e.Amount
	case "generation_settle":
		r = -e.Amount
	case "refund_reserve":
		a, f = -e.Amount, e.Amount
	case "refund_release":
		a, f = e.Amount, -e.Amount
	case "refund_commit":
		f = -e.Amount
	default:
		return false
	}
	return e.AvailableDelta == a && e.ReservedDelta == r && e.RefundReservedDelta == f
}
func addBalance(balance, delta int64) (int64, error) {
	if delta > 0 && balance > math.MaxInt64-delta || delta < 0 && balance < -delta {
		return 0, ErrInvalidLedger
	}
	return balance + delta, nil
}
func RebuildLedger(events []LedgerEvent) (Balance, error) {
	var b Balance
	for _, e := range events {
		if !validEvent(e) {
			return Balance{}, ErrInvalidLedger
		}
		var err error
		b.Available, err = addBalance(b.Available, e.AvailableDelta)
		if err != nil {
			return Balance{}, err
		}
		b.Reserved, err = addBalance(b.Reserved, e.ReservedDelta)
		if err != nil {
			return Balance{}, err
		}
		b.RefundReserved, err = addBalance(b.RefundReserved, e.RefundReservedDelta)
		if err != nil {
			return Balance{}, err
		}
	}
	return b, nil
}
