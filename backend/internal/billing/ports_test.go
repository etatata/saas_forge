package billing

import (
	"context"
	"dianying.local/backend/internal/identity"
	"errors"
	"sort"
	"testing"
)

type moneyMemory struct {
	Store
	balance      Balance
	lots         map[string]CreditLot
	reservations map[string]Reservation
	allocations  map[string]Allocation
	ledger       map[string]LedgerWrite
}

func (m *moneyMemory) EnsureWallet(context.Context, string) error           { return nil }
func (m *moneyMemory) LockWallet(context.Context, string) error             { return nil }
func (m *moneyMemory) ReadBalance(context.Context, string) (Balance, error) { return m.balance, nil }
func (m *moneyMemory) ChangeWallet(_ context.Context, _ string, e LedgerEvent) error {
	m.balance.Available += e.AvailableDelta
	m.balance.Reserved += e.ReservedDelta
	m.balance.RefundReserved += e.RefundReservedDelta
	return nil
}
func (m *moneyMemory) FindLedger(_ context.Context, key string) (LedgerReceipt, bool, error) {
	row, ok := m.ledger[key]
	return LedgerReceipt{WorkspaceID: "space", Kind: row.Event.Kind, Amount: row.Event.Amount, ReservationID: row.ReservationID}, ok, nil
}
func (m *moneyMemory) FindReservation(_ context.Context, _ string, key, kind string) (Reservation, bool, error) {
	row, ok := m.reservations[key]
	if kind != "" && row.Kind != kind {
		ok = false
	}
	return row, ok, nil
}
func (m *moneyMemory) EnsureReservationUnit(_ context.Context, _, key, _ string) (string, error) {
	return key, nil
}
func (m *moneyMemory) InsertLot(_ context.Context, _, id, _, _ string, amount int64) error {
	m.lots[id] = CreditLot{ID: id, Available: amount}
	return nil
}
func (m *moneyMemory) InsertReservation(_ context.Context, _, key string, row Reservation) error {
	m.reservations[key] = row
	return nil
}
func (m *moneyMemory) ReadAvailableLots(context.Context, string) ([]CreditLot, error) {
	out := []CreditLot{}
	for _, row := range m.lots {
		if row.Available > 0 {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (m *moneyMemory) InsertAllocation(_ context.Context, _, id, lot, _ string, amount int64) error {
	m.allocations[id] = Allocation{ID: id, LotID: lot, Amount: amount}
	return nil
}
func (m *moneyMemory) ChangeLotAvailable(_ context.Context, id string, delta int64) error {
	row := m.lots[id]
	row.Available += delta
	m.lots[id] = row
	return nil
}
func (m *moneyMemory) ReadAllocations(context.Context, string) ([]Allocation, error) {
	out := []Allocation{}
	for _, row := range m.allocations {
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (m *moneyMemory) ChangeAllocation(_ context.Context, id string, settled, released int64, _ string) error {
	row := m.allocations[id]
	row.Settled += settled
	row.Released += released
	m.allocations[id] = row
	return nil
}
func (m *moneyMemory) AllocationRemainder(context.Context, string) (int64, error) {
	var sum int64
	for _, row := range m.allocations {
		sum += row.Amount - row.Settled - row.Released
	}
	return sum, nil
}
func (m *moneyMemory) SetReservationStatus(_ context.Context, id, status string) error {
	for key, row := range m.reservations {
		if row.ID == id {
			row.Status = status
			m.reservations[key] = row
		}
	}
	return nil
}
func (m *moneyMemory) AppendLedger(_ context.Context, _ string, row LedgerWrite) error {
	m.ledger[row.Key] = row
	return nil
}
func TestMoneyDomainAllocationAndLedgerConservationWithoutSQL(t *testing.T) {
	m := &moneyMemory{lots: map[string]CreditLot{}, reservations: map[string]Reservation{}, allocations: map[string]Allocation{}, ledger: map[string]LedgerWrite{}}
	s := New(func(_ context.Context, _ identity.Session, _ string, fn func(Store) error) error { return fn(m) }, nil)
	s = s.WithLegacyTransactions(LegacyTransactions{Generation: func(_ context.Context, _ identity.Session, _ string, fn func(GenerationSettlementStore) error) error {
		return fn(m)
	}})
	ctx := context.Background()
	session := identity.Session{IdentityDomain: identity.Merchant, UserID: "user"}
	for _, amount := range []int64{100, 100} {
		if err := s.Grant(ctx, session, "space", "grant", amount); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Reserve(ctx, session, "space", "reserve", 60); err != nil {
		t.Fatal(err)
	}
	if err := s.Reserve(ctx, session, "space", "reserve", 60); err != nil {
		t.Fatal(err)
	}
	if err := s.Reserve(ctx, session, "space", "reserve", 61); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("replay changed amount", err)
	}
	if err := s.Settle(ctx, session, "space", "reserve", 40); err != nil {
		t.Fatal(err)
	}
	if err := s.Release(ctx, session, "space", "reserve", 20); err != nil {
		t.Fatal(err)
	}
	if err := s.Release(ctx, session, "space", "reserve", 20); err != nil {
		t.Fatal("release replay", err)
	}
	if m.balance != (Balance{Available: 60}) || len(m.ledger) != 4 {
		t.Fatalf("money/receipt mismatch: %+v count=%d", m.balance, len(m.ledger))
	}
	// Rebuild in causal order, independently of the mutable wallet projection.
	events := []LedgerEvent{m.ledger["grant"].Event, m.ledger["reserve"].Event, m.ledger["reserve:settle"].Event, m.ledger["reserve:release"].Event}
	rebuilt, err := RebuildLedger(events)
	if err != nil || rebuilt != m.balance {
		t.Fatal("ledger rebuild", rebuilt, err)
	}
	var available int64
	for _, lot := range m.lots {
		available += lot.Available
	}
	if available != 60 {
		t.Fatal("lot balance", available)
	}
	for _, row := range m.allocations {
		if row.Settled+row.Released != row.Amount {
			t.Fatal("unconserved allocation", row)
		}
	}
}

func (m *moneyMemory) HasReservationProtection(context.Context, string) (bool, error) {
	return false, nil
}

func (m *moneyMemory) ReadSettlementHistory(context.Context, string, string, string) ([]SettlementReceipt, error) {
	return nil, nil
}

func (m *moneyMemory) RequiresScopedGenerationSettlement(context.Context, string, string) (bool, error) {
	return false, nil
}
