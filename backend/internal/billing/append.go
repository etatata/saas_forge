package billing

import (
	"context"
	"dianying.local/backend/internal/identity"
)

func ledgerReplay(ctx context.Context, store ledgerFinder, wid, key, kind string, amount int64) (bool, error) {
	row, found, err := store.FindLedger(ctx, key)
	if err != nil || !found {
		return false, err
	}
	if row.WorkspaceID != wid || row.Kind != kind || row.Amount != amount {
		return false, identity.ErrConflict
	}
	return true, nil
}
func eventFor(kind string, amount int64) LedgerEvent {
	e := LedgerEvent{Kind: kind, Amount: amount}
	switch kind {
	case "grant", "generation_refund":
		e.AvailableDelta = amount
	case "adjustment_debit":
		e.AvailableDelta = -amount
	case "generation_reserve":
		e.AvailableDelta = -amount
		e.ReservedDelta = amount
	case "generation_release":
		e.AvailableDelta = amount
		e.ReservedDelta = -amount
	case "generation_settle":
		e.ReservedDelta = -amount
	case "refund_reserve":
		e.AvailableDelta = -amount
		e.RefundReservedDelta = amount
	case "refund_release":
		e.AvailableDelta = amount
		e.RefundReservedDelta = -amount
	case "refund_commit":
		e.RefundReservedDelta = -amount
	}
	return e
}
func (s *Service) appendLedger(ctx context.Context, store ledgerAppender, wid, key, kind string, amount int64, reservation, lot string) error {
	event := eventFor(kind, amount)
	if !validEvent(event) {
		return ErrInvalidLedger
	}
	action := "reserved"
	switch kind {
	case "generation_settle", "refund_commit":
		action = "settled"
	case "generation_release", "refund_release":
		action = "released"
	}
	return store.AppendLedger(ctx, wid, LedgerWrite{ID: identity.NewID(), Key: key, ReservationID: reservation, LotID: lot, AllocationAction: action, Event: event, At: s.now().UTC()})
}
