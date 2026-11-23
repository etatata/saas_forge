package credits

import "testing"

func TestRefundCreatesReverseLedgerEntry(t *testing.T) {
	ledger := NewLedger()
	entry, err := ledger.Append("w1", 10, "purchase", "purchase-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Refund(entry); err != nil {
		t.Fatal(err)
	}
	if ledger.Balance("w1") != 0 {
		t.Fatalf("balance = %d, want 0", ledger.Balance("w1"))
	}
}
