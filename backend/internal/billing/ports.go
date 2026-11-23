package billing

import (
	"context"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"time"
)

type LedgerReceipt struct {
	ID, WorkspaceID, Kind, ReservationID, LotID string
	Amount                                      int64
}
type Reservation struct {
	ID, Status, Kind, UnitID string
	Amount                   int64
}
type CreditLot struct {
	ID        string
	Available int64
}
type Allocation struct {
	ID, LotID                 string
	Amount, Settled, Released int64
}
type QuoteRecord struct {
	ID, WorkspaceID, Key, Status string
	ExpiresAt                    *time.Time
	Scope, Snapshot              json.RawMessage
}
type LedgerWrite struct {
	ID, Key, ReservationID, LotID, AllocationAction string
	Event                                           LedgerEvent
	At                                              time.Time
}

// Store 只提供绑定同一授权事务的账务事实，不暴露连接或事务生命周期。
type Store interface {
	EnsureWallet(context.Context, string) error
	LockWallet(context.Context, string) error
	ReadBalance(context.Context, string) (Balance, error)
	ChangeWallet(context.Context, string, LedgerEvent) error
	FindLedger(context.Context, string) (LedgerReceipt, bool, error)
	FindReservationAction(context.Context, string, string, string) (int64, bool, error)
	FindReservation(context.Context, string, string, string) (Reservation, bool, error)
	EnsureReservationUnit(context.Context, string, string, string) (string, error)
	InsertLot(context.Context, string, string, string, string, int64) error
	InsertReservation(context.Context, string, string, Reservation) error
	ReadAvailableLots(context.Context, string) ([]CreditLot, error)
	InsertAllocation(context.Context, string, string, string, string, int64) error
	ChangeLotAvailable(context.Context, string, int64) error
	ReadAllocations(context.Context, string) ([]Allocation, error)
	ChangeAllocation(context.Context, string, int64, int64, string) error
	AllocationRemainder(context.Context, string) (int64, error)
	SetReservationStatus(context.Context, string, string) error
	AppendLedger(context.Context, string, LedgerWrite) error
	InsertQuote(context.Context, string, QuoteRecord) (bool, error)
	ReadQuote(context.Context, string, string, bool) (QuoteRecord, error)
	FindQuote(context.Context, string) (QuoteRecord, bool, error)
	QuoteMatches(context.Context, string, string, json.RawMessage, json.RawMessage) (bool, error)
	ConfirmQuote(context.Context, string) error
	LockQuoteIntent(context.Context, string, string) (string, error)
	InsertDispatch(context.Context, string, string, string) error
}
type Transactions func(context.Context, identity.Session, string, func(Store) error) error
