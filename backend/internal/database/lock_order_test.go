package database

import "testing"

// A reversed lock hierarchy (task -> wallet) can deadlock against confirmation.
func TestLockOrderRejectsReverseHierarchy(t *testing.T) {
	var order LockOrder
	if err := order.Check(TaskLock, "task-a"); err != nil {
		t.Fatal(err)
	}
	if err := order.Check(WalletLock, "wallet-a"); err == nil {
		t.Fatal("reverse lock hierarchy was accepted")
	}
}

// Unsorted row identities at one level can deadlock two concurrent transactions.
func TestLockOrderRejectsUnsortedRows(t *testing.T) {
	var order LockOrder
	if err := order.Check(ProjectLock, "project-b"); err != nil {
		t.Fatal(err)
	}
	if err := order.Check(ProjectLock, "project-a"); err == nil {
		t.Fatal("reverse row order was accepted")
	}
	if err := order.Check(WalletLock, "wallet-a"); err != nil {
		t.Fatal(err)
	}
	if err := order.Check(ReservationLock, "reservation-a"); err != nil {
		t.Fatal(err)
	}
	if err := order.Check(TaskLock, "task-a"); err != nil {
		t.Fatal(err)
	}
}

func TestLockOrderRejectsInvalidIdentity(t *testing.T) {
	var order LockOrder
	if err := order.Check(0, "a"); err == nil {
		t.Fatal("unknown lock level was accepted")
	}
	if err := order.Check(ProjectLock, ""); err == nil {
		t.Fatal("empty row identity was accepted")
	}
}
