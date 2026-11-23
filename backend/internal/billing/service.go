package billing

import (
	"context"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrUnavailable = errors.New("billing unavailable")
var ErrInsufficientCredits = fmt.Errorf("insufficient credits: %w", identity.ErrConflict)
var ErrQuoteExpired = fmt.Errorf("quote expired: %w", identity.ErrConflict)

type Service struct {
	transactions Transactions
	legacy       LegacyTransactions
	now          kernel.Clock
}
type Wallet struct{ Available, Reserved, RefundReserved int64 }
type Quote struct {
	ID         string
	MaxCredits int64
	ExpiresAt  time.Time
	Status     string
}
type QuoteSpec struct {
	ConfirmationID              string
	RequestHash                 string
	Lines                       []QuoteLineSpec
	ID                          string
	EstimateCredits, MaxCredits int64
	ProjectRef                  string
	ProjectRevision             int64
	Scope, ParameterSnapshot    json.RawMessage
}

func New(transactions Transactions, now kernel.Clock) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{transactions: transactions, now: now}
}
func (s *Service) with(ctx context.Context, session identity.Session, wid string, fn func(Store) error) error {
	if s == nil || s.transactions == nil {
		return ErrUnavailable
	}
	return s.transactions(ctx, session, wid, fn)
}
func lockWallet(ctx context.Context, store walletLocker, wid string) error {
	if err := store.EnsureWallet(ctx, wid); err != nil {
		return err
	}
	return store.LockWallet(ctx, wid)
}
func (s *Service) Grant(ctx context.Context, session identity.Session, wid, key string, amount int64) error {
	if amount <= 0 || key == "" {
		return identity.ErrInvalid
	}
	return s.with(ctx, session, wid, func(store Store) error {
		if err := lockWallet(ctx, store, wid); err != nil {
			return err
		}
		if replay, err := ledgerReplay(ctx, store, wid, key, "grant", amount); err != nil || replay {
			return err
		}
		lot := identity.NewID()
		if err := store.InsertLot(ctx, wid, lot, "grant", key, amount); err != nil {
			return err
		}
		if err := s.appendLedger(ctx, store, wid, key, "grant", amount, "", lot); err != nil {
			return err
		}
		return store.ChangeWallet(ctx, wid, eventFor("grant", amount))
	})
}
func (s *Service) GetBalance(ctx context.Context, session identity.Session, wid string) (Balance, error) {
	var out Balance
	err := s.with(ctx, session, wid, func(store Store) error {
		if err := store.EnsureWallet(ctx, wid); err != nil {
			return err
		}
		var err error
		out, err = store.ReadBalance(ctx, wid)
		return err
	})
	return out, err
}
func (s *Service) GetWallet(ctx context.Context, session identity.Session, wid string) (Wallet, error) {
	b, err := s.GetBalance(ctx, session, wid)
	return Wallet{b.Available, b.Reserved, b.RefundReserved}, err
}
func (s *Service) reserve(ctx context.Context, store Store, wid, key, kind string, amount int64) error {
	if amount <= 0 || key == "" {
		return identity.ErrInvalid
	}
	if err := lockWallet(ctx, store, wid); err != nil {
		return err
	}
	return s.reserveWalletLocked(ctx, store, wid, key, kind, amount)
}

// reserveWalletLocked is used only after the caller holds this workspace wallet.
func (s *Service) reserveWalletLocked(ctx context.Context, store Store, wid, key, kind string, amount int64) error {
	action := kind + "_reserve"
	if replay, err := ledgerReplay(ctx, store, wid, key, action, amount); err != nil || replay {
		return err
	}
	old, found, err := store.FindReservation(ctx, wid, key, "")
	if err != nil {
		return err
	}
	if found {
		if old.Amount != amount || old.Kind != kind {
			return identity.ErrConflict
		}
		return nil
	}
	balance, err := store.ReadBalance(ctx, wid)
	if err != nil {
		return err
	}
	if balance.Available < amount {
		return ErrInsufficientCredits
	}
	unit, err := store.EnsureReservationUnit(ctx, wid, key, kind)
	if err != nil {
		return err
	}
	row := Reservation{ID: identity.NewID(), Status: "open", Kind: kind, Amount: amount, UnitID: unit}
	if err := store.InsertReservation(ctx, wid, key, row); err != nil {
		return err
	}
	lots, err := store.ReadAvailableLots(ctx, wid)
	if err != nil {
		return err
	}
	remaining := amount
	for _, lot := range lots {
		if remaining == 0 {
			break
		}
		take := lot.Available
		if take > remaining {
			take = remaining
		}
		if err := store.InsertAllocation(ctx, wid, identity.NewID(), lot.ID, row.ID, take); err != nil {
			return err
		}
		if err := store.ChangeLotAvailable(ctx, lot.ID, -take); err != nil {
			return err
		}
		remaining -= take
	}
	if remaining != 0 {
		return identity.ErrConflict
	}
	if err := s.appendLedger(ctx, store, wid, key, action, amount, row.ID, ""); err != nil {
		return err
	}
	return store.ChangeWallet(ctx, wid, eventFor(action, amount))
}
func (s *Service) ReserveTx(ctx context.Context, store Store, wid, key string, amount int64) error {
	return s.reserve(ctx, store, wid, key, "generation", amount)
}
func (s *Service) Reserve(ctx context.Context, session identity.Session, wid, key string, amount int64) error {
	return s.with(ctx, session, wid, func(store Store) error { return s.ReserveTx(ctx, store, wid, key, amount) })
}
func (s *Service) ReserveRefund(ctx context.Context, session identity.Session, wid, key string, amount int64) error {
	return s.with(ctx, session, wid, func(store Store) error { return s.reserve(ctx, store, wid, key, "refund", amount) })
}
func changeAllocations(ctx context.Context, store allocationChanger, reservation string, amount int64, release bool) error {
	rows, err := store.ReadAllocations(ctx, reservation)
	if err != nil {
		return err
	}
	remaining := amount
	for _, row := range rows {
		if remaining == 0 {
			break
		}
		free := row.Amount - row.Settled - row.Released
		if free <= 0 {
			continue
		}
		take := free
		if take > remaining {
			take = remaining
		}
		settled, released := int64(0), int64(0)
		status := "partially_settled"
		if release {
			released = take
			if row.Released+take+row.Settled == row.Amount {
				status = "released"
			}
		} else {
			settled = take
			if row.Settled+take+row.Released == row.Amount {
				status = "settled"
			}
		}
		if err := store.ChangeAllocation(ctx, row.ID, settled, released, status); err != nil {
			return err
		}
		if release {
			if err := store.ChangeLotAvailable(ctx, row.LotID, take); err != nil {
				return err
			}
		}
		remaining -= take
	}
	if remaining != 0 {
		return identity.ErrConflict
	}
	return nil
}
func (s *Service) ReleaseRefund(ctx context.Context, session identity.Session, wid, key string, amount int64) error {
	return s.with(ctx, session, wid, func(store Store) error {
		if err := lockWallet(ctx, store, wid); err != nil {
			return err
		}
		if amount <= 0 || key == "" {
			return identity.ErrInvalid
		}
		row, found, err := store.FindReservation(ctx, wid, key, "refund")
		if err != nil {
			return err
		}
		if !found {
			return identity.ErrNotFound
		}
		if row.Status == "committed" {
			return identity.ErrConflict
		}
		ledgerKey := key + ":release"
		old, found, err := store.FindReservationAction(ctx, wid, ledgerKey, row.ID)
		if err != nil {
			return err
		}
		if found {
			if old != amount {
				return identity.ErrConflict
			}
			return nil
		}
		remaining, err := store.AllocationRemainder(ctx, row.ID)
		if err != nil {
			return err
		}
		if amount != remaining {
			return identity.ErrConflict
		}
		if err := changeAllocations(ctx, store, row.ID, amount, true); err != nil {
			return err
		}
		if err := s.appendLedger(ctx, store, wid, ledgerKey, "refund_release", amount, row.ID, ""); err != nil {
			return err
		}
		if err := store.ChangeWallet(ctx, wid, eventFor("refund_release", amount)); err != nil {
			return err
		}
		return store.SetReservationStatus(ctx, row.ID, "released")
	})
}
func (s *Service) CommitRefund(ctx context.Context, session identity.Session, wid, key string, amount int64) error {
	return s.with(ctx, session, wid, func(store Store) error {
		if err := lockWallet(ctx, store, wid); err != nil {
			return err
		}
		if amount <= 0 || key == "" {
			return identity.ErrInvalid
		}
		row, found, err := store.FindReservation(ctx, wid, key, "refund")
		if err != nil {
			return err
		}
		if !found {
			return identity.ErrNotFound
		}
		ledgerKey := key + ":commit"
		old, found, err := store.FindReservationAction(ctx, wid, ledgerKey, row.ID)
		if err != nil {
			return err
		}
		if found {
			if old != amount {
				return identity.ErrConflict
			}
			return nil
		}
		if row.Status == "released" || row.Status == "committed" || amount > row.Amount {
			return identity.ErrConflict
		}
		if err := changeAllocations(ctx, store, row.ID, amount, false); err != nil {
			return err
		}
		if err := s.appendLedger(ctx, store, wid, ledgerKey, "refund_commit", amount, row.ID, ""); err != nil {
			return err
		}
		if err := store.ChangeWallet(ctx, wid, eventFor("refund_commit", amount)); err != nil {
			return err
		}
		if amount == row.Amount {
			return store.SetReservationStatus(ctx, row.ID, "committed")
		}
		return nil
	})
}
func (s *Service) finishGeneration(ctx context.Context, session identity.Session, wid, key string, amount int64, release bool) error {
	if s == nil || s.legacy.Generation == nil {
		return ErrUnavailable
	}
	return s.legacy.Generation(ctx, session, wid, func(store GenerationSettlementStore) error {
		if err := lockWallet(ctx, store, wid); err != nil {
			return err
		}
		if amount <= 0 || key == "" {
			return identity.ErrInvalid
		}
		row, found, err := store.FindReservation(ctx, wid, key, "generation")
		if err != nil {
			return err
		}
		if !found {
			return identity.ErrNotFound
		}
		scoped, err := store.RequiresScopedGenerationSettlement(ctx, wid, row.UnitID)
		if err != nil {
			return err
		}
		if scoped {
			return identity.ErrConflict
		}
		rows, e := store.ReadSettlementHistory(ctx, wid, row.UnitID, "")
		if e != nil {
			return e
		}
		if len(rows) > 0 {
			return identity.ErrConflict
		}
		suffix, action := ":settle", "generation_settle"
		if release {
			suffix, action = ":release", "generation_release"
		}
		if replay, err := ledgerReplay(ctx, store, wid, key+suffix, action, amount); err != nil || replay {
			return err
		}
		if amount > row.Amount || row.Status == "released" || row.Status == "settled" {
			return identity.ErrConflict
		}
		{
			protected, err := store.HasReservationProtection(ctx, row.ID)
			if err != nil {
				return err
			}
			if protected {
				return identity.ErrConflict
			}
		}
		if err := changeAllocations(ctx, store, row.ID, amount, release); err != nil {
			return err
		}
		if err := s.appendLedger(ctx, store, wid, key+suffix, action, amount, row.ID, ""); err != nil {
			return err
		}
		if err := store.ChangeWallet(ctx, wid, eventFor(action, amount)); err != nil {
			return err
		}
		if release {
			remaining, err := store.AllocationRemainder(ctx, row.ID)
			if err != nil {
				return err
			}
			if remaining == 0 {
				return store.SetReservationStatus(ctx, row.ID, "released")
			}
		} else if amount == row.Amount {
			return store.SetReservationStatus(ctx, row.ID, "settled")
		}
		return nil
	})
}
func (s *Service) Release(ctx context.Context, session identity.Session, wid, key string, amount int64) error {
	return s.finishGeneration(ctx, session, wid, key, amount, true)
}
func (s *Service) Settle(ctx context.Context, session identity.Session, wid, key string, amount int64) error {
	return s.finishGeneration(ctx, session, wid, key, amount, false)
}

// Refund preserves the legacy single-action API while requiring the exact
// original settlement. New consumers use explicit per-completion dispositions.
func (s *Service) Refund(ctx context.Context, session identity.Session, wid, key string, amount int64) error {
	if amount <= 0 || key == "" {
		return identity.ErrInvalid
	}
	if s == nil || s.legacy.Refund == nil {
		return ErrUnavailable
	}
	return s.legacy.Refund(ctx, session, wid, func(store SettlementRefundStore) error {
		if err := lockWallet(ctx, store, wid); err != nil {
			return err
		}
		row, found, err := store.FindReservation(ctx, wid, key, "generation")
		if err != nil {
			return err
		}
		if !found {
			return identity.ErrNotFound
		}
		original, found, err := store.FindLedger(ctx, key+":settle")
		if err != nil {
			return err
		}
		if !found || original.WorkspaceID != wid || original.ReservationID != row.ID || original.Kind != "generation_settle" || amount > original.Amount {
			return identity.ErrConflict
		}
		if replay, err := ledgerReplay(ctx, store, wid, key+":refund", "generation_refund", amount); err != nil || replay {
			return err
		}
		_, err = s.returnSettlement(ctx, store, wid, row, key+":refund", original.ID, amount)
		return err
	})
}
func (s *Service) CreateQuoteWithSpec(ctx context.Context, session identity.Session, wid string, spec QuoteSpec) (Quote, error) {
	q := Quote{ID: spec.ID, MaxCredits: spec.MaxCredits, ExpiresAt: s.now().UTC().Add(15 * time.Minute), Status: "open"}
	err := s.with(ctx, session, wid, func(store Store) error {
		if err := s.createQuoteTx(ctx, store, wid, spec, q.ExpiresAt); err != nil {
			return err
		}
		var err error
		q, err = s.QuoteTx(ctx, store, wid, spec.ID)
		return err
	})
	if err != nil {
		return Quote{}, err
	}
	return q, nil
}
func (s *Service) createQuoteTx(ctx context.Context, store Store, wid string, spec QuoteSpec, expires time.Time) error {
	if spec.ConfirmationID != "" && !quoteIdentity.MatchString(spec.ConfirmationID) {
		return identity.ErrInvalid
	}
	if spec.ID == "" {
		return identity.ErrInvalid
	}
	calculated, err := CalculateQuote(spec.Lines)
	if err != nil {
		return err
	}
	if spec.EstimateCredits != 0 && spec.EstimateCredits != calculated.EstimateCredits || spec.MaxCredits != 0 && spec.MaxCredits != calculated.MaxCredits {
		return identity.ErrInvalid
	}
	spec.EstimateCredits, spec.MaxCredits = calculated.EstimateCredits, calculated.MaxCredits
	scope := spec.Scope
	if len(scope) == 0 {
		scope = json.RawMessage(`{}`)
	}
	var purpose struct{ Kind string }
	for _, line := range calculated.Lines {
		if line.TaskWaitCarry != nil && (json.Unmarshal(scope, &purpose) != nil || purpose.Kind != TaskWaitRecoveryQuoteKind) {
			return identity.ErrInvalid
		}
	}
	facts := map[string]any{"estimateCredits": spec.EstimateCredits, "maxCredits": spec.MaxCredits, "lines": calculated.Lines, "requestHash": spec.RequestHash, "projectRef": spec.ProjectRef, "projectRevision": spec.ProjectRevision, "scope": scope, "parameterSnapshot": spec.ParameterSnapshot}
	if spec.ConfirmationID != "" {
		facts["confirmationId"] = spec.ConfirmationID
	}
	snapshot, err := json.Marshal(facts)
	if err != nil {
		return err
	}
	inserted, err := store.InsertQuote(ctx, wid, QuoteRecord{ID: identity.NewID(), Key: "quote:" + spec.ID, Scope: scope, Snapshot: snapshot, ExpiresAt: &expires})
	if err != nil || inserted {
		return err
	}
	matches, err := store.QuoteMatches(ctx, wid, spec.ID, scope, snapshot)
	if err != nil {
		return err
	}
	if !matches {
		return identity.ErrConflict
	}
	return nil
}
func (s *Service) CreateQuoteTx(ctx context.Context, store Store, wid string, spec QuoteSpec, expires time.Time) error {
	if s == nil || store == nil {
		return identity.ErrInvalid
	}
	return s.createQuoteTx(ctx, store, wid, spec, expires)
}
func (s *Service) ConfirmQuote(ctx context.Context, session identity.Session, wid, id string) error {
	if id == "" {
		return identity.ErrInvalid
	}
	return s.with(ctx, session, wid, func(store Store) error { _, err := s.ConfirmQuoteTx(ctx, store, wid, id, s.now); return err })
}

type QuoteConfirmationCheck func(context.Context, Reservation, kernel.Clock) error

// ConfirmQuoteTx samples the trusted clock after lock waits, not at call entry.
func (s *Service) ConfirmQuoteTx(ctx context.Context, store Store, wid, id string, clock kernel.Clock, checks ...QuoteConfirmationCheck) (string, error) {
	return s.confirmScopedQuoteTx(ctx, store, wid, id, "", "", clock, checks)
}

// ConfirmTaskWaitRecoveryQuoteTx consumes the exact new intent. The database
// requires its recovery run and outcome before the caller can commit funds.
func (s *Service) ConfirmTaskWaitRecoveryQuoteTx(ctx context.Context, store Store, wid, id, intent string, clock kernel.Clock, checks ...QuoteConfirmationCheck) (string, error) {
	if !quoteIdentity.MatchString(intent) {
		return "", identity.ErrInvalid
	}
	return s.confirmScopedQuoteTx(ctx, store, wid, id, TaskWaitRecoveryQuoteKind, intent, clock, checks)
}

func (s *Service) ConfirmMarketingRegenerationQuoteTx(ctx context.Context, store Store, wid, id, intent string, clock kernel.Clock, checks ...QuoteConfirmationCheck) (string, error) {
	if !quoteIdentity.MatchString(intent) {
		return "", identity.ErrInvalid
	}
	return s.confirmScopedQuoteTx(ctx, store, wid, id, MarketingRegenerationQuoteKind, intent, clock, checks)
}

func (s *Service) confirmScopedQuoteTx(ctx context.Context, store Store, wid, id, kind, intent string, clock kernel.Clock, checks []QuoteConfirmationCheck) (string, error) {
	if s == nil || store == nil || id == "" || clock == nil {
		return "", identity.ErrInvalid
	}
	row, err := store.ReadQuote(ctx, wid, id, false)
	if err != nil {
		return "", err
	}
	var binding struct {
		ConfirmationID string `json:"confirmationId"`
	}
	if json.Unmarshal(row.Snapshot, &binding) != nil {
		return "", identity.ErrConflict
	}
	if binding.ConfirmationID != "" {
		if !quoteIdentity.MatchString(binding.ConfirmationID) {
			return "", identity.ErrConflict
		}
		unit, err := store.LockQuoteIntent(ctx, wid, binding.ConfirmationID)
		if err != nil {
			return "", err
		}
		if unit != "" && unit != row.ID {
			return "", identity.ErrConflict
		}
	}
	row, err = store.ReadQuote(ctx, wid, id, true)
	if err != nil {
		return "", err
	}
	var locked struct {
		ConfirmationID string `json:"confirmationId"`
	}
	if json.Unmarshal(row.Snapshot, &locked) != nil || locked.ConfirmationID != binding.ConfirmationID {
		return "", identity.ErrConflict
	}
	var scope struct{ Kind string }
	_ = json.Unmarshal(row.Scope, &scope)
	scoped := scope.Kind == TaskWaitRecoveryQuoteKind || scope.Kind == MarketingRegenerationQuoteKind
	if scoped != (kind != "") || scoped && (kind != scope.Kind || locked.ConfirmationID != intent) {
		return "", identity.ErrConflict
	}
	if row.Status == "confirmed" {
		return row.ID, nil
	}
	if row.Status != "open" || row.ExpiresAt == nil {
		return "", identity.ErrConflict
	}
	maximum, err := frozenQuoteMaximum(row.Snapshot)
	if err != nil {
		return "", err
	}
	if err := lockWallet(ctx, store, wid); err != nil {
		return "", err
	}
	checkExpiry := func() error {
		at := clock()
		if at.IsZero() {
			return identity.ErrInvalid
		}
		if !row.ExpiresAt.After(at) {
			return ErrQuoteExpired
		}
		return nil
	}
	if err := checkExpiry(); err != nil {
		return "", err
	}
	if err := s.reserveWalletLocked(ctx, store, wid, "quote:"+id, "generation", maximum); err != nil {
		return "", err
	}
	if len(checks) != 0 {
		reservation, found, err := store.FindReservation(ctx, wid, "quote:"+id, "generation")
		if err != nil {
			return "", err
		}
		if !found || reservation.UnitID != row.ID || reservation.Amount != maximum {
			return "", kernel.ErrConflict
		}
		for _, check := range checks {
			if err := check(ctx, reservation, clock); err != nil {
				return "", err
			}
		}
	}
	// Allocation or persistence waits must not spend the old decision time.
	if err := checkExpiry(); err != nil {
		return "", err
	}
	if err := store.ConfirmQuote(ctx, row.ID); err != nil {
		return "", err
	}
	if err := store.InsertDispatch(ctx, wid, "quote:"+id, row.ID); err != nil {
		return "", err
	}
	return row.ID, nil
}
