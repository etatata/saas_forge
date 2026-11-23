package billing

import (
	"context"
	"errors"
	"testing"

	"dianying.local/backend/internal/identity"
)

type historicalMoneyMemory struct {
	*moneyMemory
	history    []SettlementReceipt
	historyErr error
}

func (m *historicalMoneyMemory) ReadSettlementHistory(context.Context, string, string, string) ([]SettlementReceipt, error) {
	return m.history, m.historyErr
}

func TestLegacyGenerationCannotSkipPreciseHistory(t *testing.T) {
	for _, queryError := range []bool{false, true} {
		m := &historicalMoneyMemory{moneyMemory: &moneyMemory{lots: map[string]CreditLot{}, reservations: map[string]Reservation{}, allocations: map[string]Allocation{}, ledger: map[string]LedgerWrite{}}, history: []SettlementReceipt{{}}}
		want := identity.ErrConflict
		if queryError {
			want = errors.New("history unavailable")
			m.historyErr = want
		}
		s := New(func(_ context.Context, _ identity.Session, _ string, fn func(Store) error) error { return fn(m) }, nil)
		s = s.WithLegacyTransactions(LegacyTransactions{Generation: func(_ context.Context, _ identity.Session, _ string, fn func(GenerationSettlementStore) error) error {
			return fn(m)
		}})
		ctx := context.Background()
		if err := s.Grant(ctx, identity.Session{}, "space", "grant", 100); err != nil {
			t.Fatal(err)
		}
		if err := s.Reserve(ctx, identity.Session{}, "space", "reserve", 60); err != nil {
			t.Fatal(err)
		}
		before := m.balance
		for _, finish := range []func(context.Context, identity.Session, string, string, int64) error{s.Settle, s.Release} {
			if err := finish(ctx, identity.Session{}, "space", "reserve", 10); !errors.Is(err, want) || m.balance != before || len(m.ledger) != 2 {
				t.Fatalf("precise history was bypassed: err=%v balance=%+v ledger=%d", err, m.balance, len(m.ledger))
			}
		}
	}
}

type protectedMoneyMemory struct {
	*moneyMemory
	protected     bool
	protectionErr error
}

func (m *protectedMoneyMemory) HasReservationProtection(context.Context, string) (bool, error) {
	return m.protected, m.protectionErr
}

func TestLegacyGenerationProtectionAndReadFailureDoNotWrite(t *testing.T) {
	for _, queryError := range []bool{false, true} {
		m := &protectedMoneyMemory{moneyMemory: &moneyMemory{lots: map[string]CreditLot{}, reservations: map[string]Reservation{}, allocations: map[string]Allocation{}, ledger: map[string]LedgerWrite{}}, protected: true}
		want := identity.ErrConflict
		if queryError {
			want = errors.New("protection unavailable")
			m.protectionErr = want
		}
		s := New(func(_ context.Context, _ identity.Session, _ string, fn func(Store) error) error { return fn(m) }, nil).
			WithLegacyTransactions(LegacyTransactions{Generation: func(_ context.Context, _ identity.Session, _ string, fn func(GenerationSettlementStore) error) error {
				return fn(m)
			}})
		ctx := context.Background()
		if err := s.Grant(ctx, identity.Session{}, "space", "grant", 100); err != nil {
			t.Fatal(err)
		}
		if err := s.Reserve(ctx, identity.Session{}, "space", "reserve", 60); err != nil {
			t.Fatal(err)
		}
		before := m.balance
		for _, finish := range []func(context.Context, identity.Session, string, string, int64) error{s.Settle, s.Release} {
			if err := finish(ctx, identity.Session{}, "space", "reserve", 10); !errors.Is(err, want) || m.balance != before || len(m.ledger) != 2 {
				t.Fatal("protected reservation changed", err, m.balance, len(m.ledger))
			}
			for _, a := range m.allocations {
				if a.Settled != 0 || a.Released != 0 {
					t.Fatal("protected allocation changed", a)
				}
			}
		}
	}
}

func TestLegacyMethodsRejectMissingTransactionsBeforeAnyWrite(t *testing.T) {
	entered := false
	s := New(func(context.Context, identity.Session, string, func(Store) error) error { entered = true; return nil }, nil)
	for _, call := range []func(context.Context, identity.Session, string, string, int64) error{s.Settle, s.Release, s.Refund} {
		if err := call(context.Background(), identity.Session{}, "space", "action", 1); !errors.Is(err, ErrUnavailable) || entered {
			t.Fatal("missing required capability entered transaction", err, entered)
		}
	}
}

type refundQueryMemory struct {
	queryErr error
	writes   int
}

func (m *refundQueryMemory) EnsureWallet(context.Context, string) error { return nil }
func (m *refundQueryMemory) LockWallet(context.Context, string) error   { return nil }
func (m *refundQueryMemory) FindReservation(context.Context, string, string, string) (Reservation, bool, error) {
	return Reservation{ID: "reservation", Kind: "generation", Amount: 10, Status: "settled"}, true, nil
}
func (m *refundQueryMemory) FindLedger(_ context.Context, key string) (LedgerReceipt, bool, error) {
	if key == "original:settle" {
		return LedgerReceipt{ID: "settlement", WorkspaceID: "space", ReservationID: "reservation", Kind: "generation_settle", Amount: 10}, true, nil
	}
	return LedgerReceipt{}, false, nil
}
func (m *refundQueryMemory) ReadSettlementPostings(context.Context, string, string) ([]SettlementPosting, error) {
	return nil, m.queryErr
}
func (m *refundQueryMemory) ReturnAllocation(context.Context, string, int64) error {
	m.writes++
	return nil
}
func (m *refundQueryMemory) ChangeLotAvailable(context.Context, string, int64) error {
	m.writes++
	return nil
}
func (m *refundQueryMemory) AppendSettlementLedger(context.Context, string, LedgerWrite, []SettlementPosting) error {
	m.writes++
	return nil
}
func (m *refundQueryMemory) LinkSettlementReturn(context.Context, string, string, string, []SettlementPosting) error {
	m.writes++
	return nil
}
func (m *refundQueryMemory) ChangeWallet(context.Context, string, LedgerEvent) error {
	m.writes++
	return nil
}

func TestLegacyRefundOriginalPostingQueryMustSucceedBeforeWrites(t *testing.T) {
	m := &refundQueryMemory{queryErr: errors.New("original postings unavailable")}
	s := New(nil, nil).WithLegacyTransactions(LegacyTransactions{Refund: func(_ context.Context, _ identity.Session, _ string, fn func(SettlementRefundStore) error) error {
		return fn(m)
	}})
	if err := s.Refund(context.Background(), identity.Session{}, "space", "original", 5); !errors.Is(err, m.queryErr) || m.writes != 0 {
		t.Fatal("refund ignored original posting failure", err, m.writes)
	}
}
