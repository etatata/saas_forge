package billing_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"dianying.local/backend/internal/identity"
)

func TestWalletLedgerReservationsStayNonNegativeAndIdempotent(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant-1", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Grant(ctx, f.session, f.wid, "grant-1", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "generation-1", 30); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "generation-1", 30); err != nil {
		t.Fatal(err)
	}
	w, err := f.s.GetWallet(ctx, f.session, f.wid)
	if err != nil || w.Available != 70 || w.Reserved != 30 {
		t.Fatalf("wallet not conserved: %#v %v", w, err)
	}
	if err := f.s.Release(ctx, f.session, f.wid, "generation-1", 30); err != nil {
		t.Fatal(err)
	}
	w, err = f.s.GetWallet(ctx, f.session, f.wid)
	if err != nil || w.Available != 100 || w.Reserved != 0 {
		t.Fatalf("release not conserved: %#v %v", w, err)
	}
	var lotAvailable, allocated, released int64
	if err := f.db.QueryRow(`SELECT COALESCE(sum(available_amount),0) FROM billing_credit_grant_lots WHERE workspace_id=$1`, f.wid).Scan(&lotAvailable); err != nil {
		t.Fatal(err)
	}
	if err := f.db.QueryRow(`SELECT COALESCE(sum(amount),0),COALESCE(sum(released_amount),0) FROM billing_credit_allocations WHERE workspace_id=$1`, f.wid).Scan(&allocated, &released); err != nil {
		t.Fatal(err)
	}
	if lotAvailable != 100 || allocated != 30 || released != 30 {
		t.Fatalf("grant source allocation not conserved: available=%d allocated=%d released=%d", lotAvailable, allocated, released)
	}
}

func TestConcurrentReservationsConserveCanonicalWallet(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant-concurrent", 100); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, key := range []string{"generation-concurrent-a", "generation-concurrent-b"} {
		key := key
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- f.s.Reserve(ctx, f.session, f.wid, key, 75)
		}()
	}
	wg.Wait()
	close(results)
	var success, conflict int
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, identity.ErrConflict) {
			conflict++
		} else {
			t.Fatalf("unexpected concurrent reservation error: %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("concurrent reservation outcomes success=%d conflict=%d", success, conflict)
	}
	w, err := f.s.GetWallet(ctx, f.session, f.wid)
	if err != nil || w.Available != 25 || w.Reserved != 75 {
		t.Fatalf("canonical wallet not conserved after concurrent reservation: %#v %v", w, err)
	}
}

func TestSettlementAndRefundAreIdempotent(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant-s", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "generation-s", 30); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Settle(ctx, f.session, f.wid, "generation-s", 20); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Settle(ctx, f.session, f.wid, "generation-s", 20); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Refund(ctx, f.session, f.wid, "generation-s", 5); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Refund(ctx, f.session, f.wid, "generation-s", 5); err != nil {
		t.Fatal(err)
	}
	w, err := f.s.GetWallet(ctx, f.session, f.wid)
	// 100 - 30 reserved + 5 refunded = 75 available; settlement leaves
	// 10 reserved. Their total is 85, matching the net settled cost of 15.
	if err != nil || w.Available != 75 || w.Reserved != 10 {
		t.Fatalf("settlement/refund not conserved: %#v %v", w, err)
	}
	var settlements, refunds int
	if err := f.db.QueryRow(`SELECT count(*) FILTER (WHERE kind='generation_settle'),count(*) FILTER (WHERE kind='generation_refund') FROM billing_ledger WHERE workspace_id=$1`, f.wid).Scan(&settlements, &refunds); err != nil {
		t.Fatal(err)
	}
	if settlements != 1 || refunds != 1 {
		t.Fatalf("duplicate ledger events: settle=%d refund=%d", settlements, refunds)
	}
}

func TestRefundReservationIsSeparateAndIdempotent(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant-refund-freeze", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "refund-1", 25); err != nil {
		t.Fatal(err)
	}
	w, err := f.s.GetWallet(ctx, f.session, f.wid)
	if err != nil || w.Available != 75 || w.Reserved != 0 || w.RefundReserved != 25 {
		t.Fatalf("refund reserve balance=%#v err=%v", w, err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "refund-1", 25); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReleaseRefund(ctx, f.session, f.wid, "refund-1", 25); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReleaseRefund(ctx, f.session, f.wid, "refund-1", 25); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "refund-2", 30); err != nil {
		t.Fatal(err)
	}
	if err := f.s.CommitRefund(ctx, f.session, f.wid, "refund-2", 30); err != nil {
		t.Fatal(err)
	}
	if err := f.s.CommitRefund(ctx, f.session, f.wid, "refund-2", 30); err != nil {
		t.Fatal(err)
	}
	w, err = f.s.GetWallet(ctx, f.session, f.wid)
	if err != nil || w.Available != 70 || w.Reserved != 0 || w.RefundReserved != 0 {
		t.Fatalf("refund commit balance=%#v err=%v", w, err)
	}
}

func TestRefundPartialCommitReplayDoesNotMutateAllocations(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "repair-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "repair-refund", 100); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.s.CommitRefund(ctx, f.session, f.wid, "repair-refund", 20); err != nil {
			t.Fatal(err)
		}
	}
	var settled int64
	if err := f.db.QueryRow(`SELECT sum(settled_amount) FROM billing_credit_allocations WHERE workspace_id=$1`, f.wid).Scan(&settled); err != nil {
		t.Fatal(err)
	}
	if settled != 20 {
		t.Fatalf("replayed refund changed allocations: settled=%d", settled)
	}
	if err := f.s.CommitRefund(ctx, f.session, f.wid, "repair-refund", 21); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("changed commit accepted: %v", err)
	}
}

func TestRefundPartialReleaseIsRejectedWithoutTrappingBalance(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "partial-release-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "partial-release", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReleaseRefund(ctx, f.session, f.wid, "partial-release", 20); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("partial release accepted: %v", err)
	}
	if err := f.s.ReleaseRefund(ctx, f.session, f.wid, "partial-release", 100); err != nil {
		t.Fatal(err)
	}
	w, err := f.s.GetWallet(ctx, f.session, f.wid)
	if err != nil || w.Available != 100 || w.RefundReserved != 0 {
		t.Fatalf("refund trapped: %+v %v", w, err)
	}
}

func TestGenerationCannotConsumeRefundReservation(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "kind-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "kind-generation", 30); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "kind-refund", 20); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Settle(ctx, f.session, f.wid, "kind-refund", 20); err == nil {
		t.Fatal("generation settled a refund reservation")
	}
	if err := f.s.Release(ctx, f.session, f.wid, "kind-refund", 20); err == nil {
		t.Fatal("generation released a refund reservation")
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "kind-refund", 20); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("generation replay accepted refund key: %v", err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "kind-generation", 30); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("refund replay accepted generation key: %v", err)
	}
	w, err := f.s.GetWallet(ctx, f.session, f.wid)
	if err != nil || w.Available != 50 || w.Reserved != 30 || w.RefundReserved != 20 {
		t.Fatalf("wrong reservation consumed: %+v %v", w, err)
	}
}

func TestRefundRemainderCanBeReleasedAfterPartialCommit(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "remainder-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "remainder-refund", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.CommitRefund(ctx, f.session, f.wid, "remainder-refund", 20); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.s.ReleaseRefund(ctx, f.session, f.wid, "remainder-refund", 80); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.CommitRefund(ctx, f.session, f.wid, "remainder-refund", 20); err != nil {
		t.Fatalf("previous commit receipt lost: %v", err)
	}
	w, err := f.s.GetWallet(ctx, f.session, f.wid)
	if err != nil || w.Available != 80 || w.RefundReserved != 0 {
		t.Fatalf("refund remainder trapped: %+v %v", w, err)
	}
}
