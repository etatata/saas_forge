package billing

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"math"
	"time"
)

// OperationalNonpurchaseGrant is resolved from the immutable, protected ops
// origin. A source kind or a caller-supplied lot ID alone never proves eligibility.
type OperationalNonpurchaseGrant struct {
	RequestID, LedgerID, LotID, Kind string
	Amount                           int64
}
type OperationalCreditProof struct {
	RequestID, WorkspaceID, Kind string
	Amount                       int64
	Source                       *OperationalNonpurchaseGrant
}
type OperationalLot struct {
	ID, WorkspaceID, SourceKind, SourceRef string
	Amount, Available                      int64
}
type OperationalCreditStore interface {
	Store
	ReadOperationalLot(context.Context, string, string) (OperationalLot, bool, error)
}

// ApplyOperationalCreditTx resolves a protected ops intent in this same
// transaction, then follows wallet -> original lot lock order. It never changes
// an allocation, the original grant amount or a past ledger posting.
func ApplyOperationalCreditTx(ctx context.Context, store OperationalCreditStore, wid, request string, clock kernel.Clock, verify func(context.Context, string) (OperationalCreditProof, error)) (LedgerReceipt, error) {
	if store == nil || verify == nil {
		return LedgerReceipt{}, ErrUnavailable
	}
	if !quoteIdentity.MatchString(wid) || !quoteIdentity.MatchString(request) || clock == nil {
		return LedgerReceipt{}, kernel.ErrInvalid
	}
	proof, err := verify(ctx, request)
	if err != nil {
		return LedgerReceipt{}, err
	}
	if proof.RequestID != request || proof.WorkspaceID != wid || proof.Amount == 0 || proof.Amount == math.MinInt64 || (proof.Kind != "trial" && proof.Kind != "compensation" && proof.Kind != "adjustment") {
		return LedgerReceipt{}, kernel.ErrConflict
	}
	amount, kind := proof.Amount, "grant"
	if amount < 0 {
		source := proof.Source
		if proof.Kind != "adjustment" || source == nil || !quoteIdentity.MatchString(source.RequestID) || !quoteIdentity.MatchString(source.LedgerID) || !quoteIdentity.MatchString(source.LotID) || source.Amount <= 0 || (source.Kind != "trial" && source.Kind != "compensation" && source.Kind != "adjustment") {
			return LedgerReceipt{}, kernel.ErrConflict
		}
		amount, kind = -amount, "adjustment_debit"
	} else if proof.Source != nil {
		return LedgerReceipt{}, kernel.ErrConflict
	}
	if err := lockWallet(ctx, store, wid); err != nil {
		return LedgerReceipt{}, err
	}
	key := "ops-credit:" + request
	old, found, err := store.FindLedger(ctx, key)
	if err != nil {
		return LedgerReceipt{}, err
	}
	if found {
		if old.WorkspaceID != wid || old.Kind != kind || old.Amount != amount || !quoteIdentity.MatchString(old.ID) || !quoteIdentity.MatchString(old.LotID) || (proof.Source != nil && old.LotID != proof.Source.LotID) {
			return LedgerReceipt{}, kernel.ErrConflict
		}
		return old, nil
	}
	balance, err := store.ReadBalance(ctx, wid)
	if err != nil {
		return LedgerReceipt{}, err
	}
	var lot string
	if kind == "adjustment_debit" {
		source := proof.Source
		current, found, err := store.ReadOperationalLot(ctx, wid, source.LotID)
		if err != nil {
			return LedgerReceipt{}, err
		}
		expectedKind := "grant"
		if source.Kind == "adjustment" {
			expectedKind = "adjustment"
		}
		if !found || current.ID != source.LotID || current.WorkspaceID != wid || current.SourceKind != expectedKind || current.SourceRef != "ops-credit:"+source.RequestID || current.Amount != source.Amount {
			return LedgerReceipt{}, kernel.ErrConflict
		}
		original, found, err := store.FindLedger(ctx, current.SourceRef)
		if err != nil {
			return LedgerReceipt{}, err
		}
		if !found || original.ID != source.LedgerID || original.WorkspaceID != wid || original.LotID != current.ID || original.Kind != "grant" || original.Amount != current.Amount {
			return LedgerReceipt{}, kernel.ErrConflict
		}
		if current.Available < amount || balance.Available < amount {
			return LedgerReceipt{}, ErrInsufficientCredits
		}
		lot = current.ID
	} else {
		if _, err := addBalance(balance.Available, amount); err != nil {
			return LedgerReceipt{}, err
		}
	}
	at := clock().UTC().Truncate(time.Microsecond)
	if at.IsZero() {
		return LedgerReceipt{}, kernel.ErrInvalid
	}
	if kind == "adjustment_debit" {
		if err := store.ChangeLotAvailable(ctx, lot, -amount); err != nil {
			return LedgerReceipt{}, err
		}
	} else {
		lot = kernel.NewID()
		sourceKind := "grant"
		if proof.Kind == "adjustment" {
			sourceKind = "adjustment"
		}
		if err := store.InsertLot(ctx, wid, lot, sourceKind, key, amount); err != nil {
			return LedgerReceipt{}, err
		}
	}
	id := kernel.NewID()
	event := eventFor(kind, amount)
	if !validEvent(event) {
		return LedgerReceipt{}, ErrInvalidLedger
	}
	if err := store.AppendLedger(ctx, wid, LedgerWrite{ID: id, Key: key, LotID: lot, AllocationAction: "reserved", Event: event, At: at}); err != nil {
		return LedgerReceipt{}, err
	}
	if err := store.ChangeWallet(ctx, wid, event); err != nil {
		return LedgerReceipt{}, err
	}
	return LedgerReceipt{ID: id, WorkspaceID: wid, Kind: kind, LotID: lot, Amount: amount}, nil
}
