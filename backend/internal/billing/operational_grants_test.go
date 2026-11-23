package billing

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

type operationalGrantMemory struct {
	Store
	facts         map[string]LedgerReceipt
	lots, entries int
	balance       Balance
	lot           string
	sourceLot     OperationalLot
	onLock        func()
	ledgerAt      time.Time
}

func (m *operationalGrantMemory) EnsureWallet(context.Context, string) error { return nil }
func (m *operationalGrantMemory) LockWallet(context.Context, string) error {
	if m.onLock != nil {
		m.onLock()
	}
	return nil
}
func (m *operationalGrantMemory) FindLedger(_ context.Context, key string) (LedgerReceipt, bool, error) {
	r, ok := m.facts[key]
	return r, ok, nil
}
func (m *operationalGrantMemory) ReadBalance(context.Context, string) (Balance, error) {
	return m.balance, nil
}
func (m *operationalGrantMemory) InsertLot(_ context.Context, _, lot, _, _ string, amount int64) error {
	m.lot = lot
	m.lots++
	return nil
}
func (m *operationalGrantMemory) AppendLedger(_ context.Context, wid string, r LedgerWrite) error {
	m.entries++
	m.ledgerAt = r.At
	m.facts[r.Key] = LedgerReceipt{ID: r.ID, WorkspaceID: wid, Kind: r.Event.Kind, Amount: r.Event.Amount, LotID: r.LotID}
	return nil
}

func TestOperationalGrantSamplesTimeAfterWalletWaitAndRejectsOverflowBeforeFacts(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 11, 14, 2, 0, 0, 0, time.UTC)
	m := &operationalGrantMemory{facts: map[string]LedgerReceipt{}}
	m.onLock = func() { at = time.Date(2026, 11, 14, 2, 2, 0, 0, time.UTC) }
	wid, request := kernel.NewID(), kernel.NewID()
	proof := OperationalCreditProof{RequestID: request, WorkspaceID: wid, Kind: "compensation", Amount: 300}
	verify := func(context.Context, string) (OperationalCreditProof, error) { return proof, nil }
	if _, err := ApplyOperationalCreditTx(ctx, m, wid, request, func() time.Time { return at }, verify); err != nil || !m.ledgerAt.Equal(time.Date(2026, 11, 14, 2, 2, 0, 0, time.UTC)) {
		t.Fatal("posting used a pre-wait timestamp", m.ledgerAt, err)
	}
	m = &operationalGrantMemory{facts: map[string]LedgerReceipt{}, balance: Balance{Available: math.MaxInt64}}
	if _, err := ApplyOperationalCreditTx(ctx, m, wid, request, func() time.Time { return at }, verify); !errors.Is(err, ErrInvalidLedger) || m.lots != 0 || m.entries != 0 {
		t.Fatal("overflow appended financial facts", m, err)
	}
}
func (m *operationalGrantMemory) ChangeWallet(_ context.Context, _ string, e LedgerEvent) error {
	m.balance.Available += e.AvailableDelta
	return nil
}
func TestOperationalGrantRequiresExactRegisteredRequestAndPostsOriginalLedgerOnce(t *testing.T) {
	ctx := context.Background()
	m := &operationalGrantMemory{facts: map[string]LedgerReceipt{}}
	wid, request := kernel.NewID(), kernel.NewID()
	at := time.Now()
	proof := OperationalCreditProof{RequestID: request, WorkspaceID: wid, Kind: "trial", Amount: 300}
	verify := func(context.Context, string) (OperationalCreditProof, error) { return proof, nil }
	first, err := ApplyOperationalCreditTx(ctx, m, wid, request, func() time.Time { return at }, verify)
	if err != nil || first.ID == "" || first.LotID != m.lot || m.balance.Available != 300 || m.lots != 1 || m.entries != 1 {
		t.Fatal(first, err)
	}
	again, err := ApplyOperationalCreditTx(ctx, m, wid, request, func() time.Time { return at }, verify)
	if err != nil || again.ID != first.ID || m.entries != 1 || m.lots != 1 || m.balance.Available != 300 {
		t.Fatal("duplicate request changed balance", again, err)
	}
	proof.Amount = 301
	if _, err := ApplyOperationalCreditTx(ctx, m, wid, request, func() time.Time { return at }, verify); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("changed source accepted", err)
	}
	proof.WorkspaceID = kernel.NewID()
	if _, err := ApplyOperationalCreditTx(ctx, m, wid, request, func() time.Time { return at }, verify); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("foreign source accepted", err)
	}
	if _, err := ApplyOperationalCreditTx(ctx, m, wid, request, func() time.Time { return at }, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("missing source verifier accepted", err)
	}
}

func (m *operationalGrantMemory) ReadOperationalLot(_ context.Context, wid, id string) (OperationalLot, bool, error) {
	if m.sourceLot.ID != id || m.sourceLot.WorkspaceID != wid {
		return OperationalLot{}, false, nil
	}
	return m.sourceLot, true, nil
}
func (m *operationalGrantMemory) ChangeLotAvailable(_ context.Context, id string, delta int64) error {
	if id != m.sourceLot.ID {
		return kernel.ErrConflict
	}
	m.sourceLot.Available += delta
	return nil
}
func TestOperationalDebitUsesOnlySpecifiedFreeLotAndDoesNotSpendItAgainOnReplay(t *testing.T) {
	ctx := context.Background()
	wid, request, original, lot, grant := kernel.NewID(), kernel.NewID(), kernel.NewID(), kernel.NewID(), kernel.NewID()
	origin := &OperationalNonpurchaseGrant{RequestID: original, LedgerID: grant, LotID: lot, Kind: "trial", Amount: 300}
	proof := OperationalCreditProof{RequestID: request, WorkspaceID: wid, Kind: "adjustment", Amount: -50, Source: origin}
	sourceKey := "ops-credit:" + original
	m := &operationalGrantMemory{facts: map[string]LedgerReceipt{sourceKey: {ID: grant, WorkspaceID: wid, Kind: "grant", Amount: 300, LotID: lot}}, balance: Balance{Available: 400}, sourceLot: OperationalLot{ID: lot, WorkspaceID: wid, SourceKind: "grant", SourceRef: sourceKey, Amount: 300, Available: 100}}
	verify := func(context.Context, string) (OperationalCreditProof, error) { return proof, nil }
	first, err := ApplyOperationalCreditTx(ctx, m, wid, request, time.Now, verify)
	if err != nil || first.Kind != "adjustment_debit" || first.Amount != 50 || first.LotID != lot || m.sourceLot.Available != 50 || m.balance.Available != 350 || m.lots != 0 || m.entries != 1 {
		t.Fatal("debit borrowed or rewrote original source", first, err)
	}
	m.sourceLot.Available = 0
	if again, err := ApplyOperationalCreditTx(ctx, m, wid, request, time.Now, verify); err != nil || again.ID != first.ID || m.entries != 1 || m.balance.Available != 350 {
		t.Fatal("historical debit spent source again", again, err)
	}
	proof.RequestID = kernel.NewID()
	proof.Amount = -51
	m.sourceLot.Available = 50
	if _, err := ApplyOperationalCreditTx(ctx, m, wid, proof.RequestID, time.Now, verify); !errors.Is(err, ErrInsufficientCredits) || m.entries != 1 || m.sourceLot.Available != 50 || m.balance.Available != 350 {
		t.Fatal("other wallet funds covered insufficient source", err)
	}
	proof.Source = nil
	if _, err := ApplyOperationalCreditTx(ctx, m, wid, proof.RequestID, time.Now, verify); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("unknown origin accepted for debit", err)
	}
}
