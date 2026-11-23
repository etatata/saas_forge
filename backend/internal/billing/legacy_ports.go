package billing

import (
	"context"

	"dianying.local/backend/internal/identity"
)

type walletLocker interface {
	EnsureWallet(context.Context, string) error
	LockWallet(context.Context, string) error
}

type ledgerFinder interface {
	FindLedger(context.Context, string) (LedgerReceipt, bool, error)
}

type ledgerAppender interface {
	AppendLedger(context.Context, string, LedgerWrite) error
}

type allocationChanger interface {
	ReadAllocations(context.Context, string) ([]Allocation, error)
	ChangeAllocation(context.Context, string, int64, int64, string) error
	ChangeLotAvailable(context.Context, string, int64) error
}

// GenerationSettlementStore is the complete capability of the legacy
// single-action settlement/release path, including both required guards.
type GenerationSettlementStore interface {
	walletLocker
	ledgerFinder
	ledgerAppender
	allocationChanger
	FindReservation(context.Context, string, string, string) (Reservation, bool, error)
	ReadSettlementHistory(context.Context, string, string, string) ([]SettlementReceipt, error)
	HasReservationProtection(context.Context, string) (bool, error)
	RequiresScopedGenerationSettlement(context.Context, string, string) (bool, error)
	ChangeWallet(context.Context, string, LedgerEvent) error
	AllocationRemainder(context.Context, string) (int64, error)
	SetReservationStatus(context.Context, string, string) error
}

type settlementReturnStore interface {
	ReadSettlementPostings(context.Context, string, string) ([]SettlementPosting, error)
	ReturnAllocation(context.Context, string, int64) error
	ChangeLotAvailable(context.Context, string, int64) error
	AppendSettlementLedger(context.Context, string, LedgerWrite, []SettlementPosting) error
	LinkSettlementReturn(context.Context, string, string, string, []SettlementPosting) error
	ChangeWallet(context.Context, string, LedgerEvent) error
}

// SettlementRefundStore exposes the original settlement and its exact
// allocation return; it does not require unrelated completion or repair ports.
type SettlementRefundStore interface {
	walletLocker
	ledgerFinder
	settlementReturnStore
	FindReservation(context.Context, string, string, string) (Reservation, bool, error)
}

// LegacyTransactions keeps each old API bound to an explicitly complete
// capability in the same authorized transaction as its wallet and ledger writes.
type LegacyTransactions struct {
	Generation func(context.Context, identity.Session, string, func(GenerationSettlementStore) error) error
	Refund     func(context.Context, identity.Session, string, func(SettlementRefundStore) error) error
}

func (s *Service) WithLegacyTransactions(transactions LegacyTransactions) *Service {
	if s == nil {
		return nil
	}
	bound := *s
	bound.legacy = transactions
	return &bound
}
