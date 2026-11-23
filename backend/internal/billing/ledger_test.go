package billing

import (
	"math"
	"testing"
)

func TestRebuildLedgerPreservesNonNegativeBalanceAndSeparatesReservationKinds(t *testing.T) {
	balance, err := RebuildLedger([]LedgerEvent{
		{Kind: "grant", AvailableDelta: 100, Amount: 100},
		{Kind: "generation_reserve", AvailableDelta: -40, ReservedDelta: 40, Amount: 40},
		{Kind: "generation_release", AvailableDelta: 20, ReservedDelta: -20, Amount: 20},
		{Kind: "refund_reserve", AvailableDelta: -10, RefundReservedDelta: 10, Amount: 10},
		{Kind: "refund_release", AvailableDelta: 10, RefundReservedDelta: -10, Amount: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if balance.Available != 80 || balance.Reserved != 20 {
		t.Fatalf("balance=%+v", balance)
	}
}

func TestRebuildLedgerRejectsNegativeOrUnknownEvents(t *testing.T) {
	if _, err := RebuildLedger([]LedgerEvent{{Kind: "generation_release", AvailableDelta: 1, ReservedDelta: -2, Amount: 2}}); err == nil {
		t.Fatal("uncovered release accepted")
	}
	if _, err := RebuildLedger([]LedgerEvent{{Kind: "mystery", AvailableDelta: 1, Amount: 1}}); err == nil {
		t.Fatal("unknown ledger kind accepted")
	}
}

func TestRebuildLedgerKeepsRefundFreezeSeparate(t *testing.T) {
	balance, err := RebuildLedger([]LedgerEvent{
		{Kind: "grant", AvailableDelta: 100, Amount: 100},
		{Kind: "refund_reserve", AvailableDelta: -25, RefundReservedDelta: 25, Amount: 25},
		{Kind: "refund_release", AvailableDelta: 25, RefundReservedDelta: -25, Amount: 25},
	})
	if err != nil {
		t.Fatal(err)
	}
	if balance.Available != 100 || balance.Reserved != 0 || balance.RefundReserved != 0 {
		t.Fatalf("balance=%+v", balance)
	}
}

func TestRebuildLedgerRejectsWrongBucketsAndOverflow(t *testing.T) {
	for _, event := range []LedgerEvent{
		{Kind: "grant", Amount: 1, AvailableDelta: 2},
		{Kind: "generation_reserve", Amount: 1, AvailableDelta: -1, RefundReservedDelta: 1},
		{Kind: "refund_release", Amount: 1, AvailableDelta: 1, ReservedDelta: -1},
		{Kind: "generation_settle", Amount: 1, ReservedDelta: -1, AvailableDelta: 1},
	} {
		if _, err := RebuildLedger([]LedgerEvent{{Kind: "grant", Amount: 10, AvailableDelta: 10}, event}); err == nil {
			t.Errorf("invalid deltas accepted: %+v", event)
		}
	}
	if _, err := RebuildLedger([]LedgerEvent{{Kind: "grant", Amount: math.MaxInt64, AvailableDelta: math.MaxInt64}, {Kind: "grant", Amount: 1, AvailableDelta: 1}}); err == nil {
		t.Fatal("overflow accepted")
	}
}
