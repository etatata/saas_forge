package credits

import "testing"

func TestReservationSettlesActualUsageAndReleasesRemainder(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Append("w1", 10, "grant", "grant"); err != nil {
		t.Fatal(err)
	}
	reservation, err := ledger.Reserve("w1", 6, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.Settle(reservation, 4); err != nil {
		t.Fatal(err)
	}
	if got := ledger.Balance("w1"); got != 6 {
		t.Fatalf("balance = %d, want 6", got)
	}
}
