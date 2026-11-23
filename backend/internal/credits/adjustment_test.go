package credits

import "testing"

func TestManualAdjustmentRequiresActorAndReason(t *testing.T) {
	ledger := NewLedger()
	if _, err := ledger.Adjust(Adjustment{WorkspaceID: "w1", Amount: 5, Key: "1"}); err == nil {
		t.Fatal("missing actor and reason should fail")
	}
	if _, err := ledger.Adjust(Adjustment{WorkspaceID: "w1", ActorID: "admin-1", Amount: 5, Reason: "support correction", Key: "1"}); err != nil {
		t.Fatal(err)
	}
	if ledger.Balance("w1") != 5 {
		t.Fatal("adjustment was not recorded")
	}
}
