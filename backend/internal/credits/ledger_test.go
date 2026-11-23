package credits

import "testing"

func TestLedgerIsIdempotentAndRejectsNegativeBalance(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Append("workspace", 10, "grant", "grant-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Append("workspace", -4, "use", "use-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Append("workspace", -7, "use", "use-2"); err != ErrInsufficient {
		t.Fatalf("expected insufficient credits, got %v", err)
	}
	if _, err := ledger.Append("workspace", 10, "grant", "grant-1"); err != nil {
		t.Fatal(err)
	}
	if got := ledger.Balance("workspace"); got != 6 {
		t.Fatalf("balance = %d, want 6", got)
	}
	if got := ledger.Recompute("workspace"); got != 6 {
		t.Fatalf("recomputed balance = %d, want 6", got)
	}
}
