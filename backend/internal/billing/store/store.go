package billingstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
)

type WorkspaceTransactions interface {
	WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error
}

type Store struct{ tx *sql.Tx }

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }
func Transactions(auth WorkspaceTransactions) billing.Transactions {
	if auth == nil {
		return nil
	}
	return func(ctx context.Context, session identity.Session, wid string, fn func(billing.Store) error) error {
		return auth.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error { return fn(New(tx)) })
	}
}
func NewService(auth WorkspaceTransactions, now kernel.Clock) *billing.Service {
	return billing.New(Transactions(auth), now).WithLegacyTransactions(LegacyTransactions(auth))
}

func LegacyTransactions(auth WorkspaceTransactions) billing.LegacyTransactions {
	if auth == nil {
		return billing.LegacyTransactions{}
	}
	return billing.LegacyTransactions{
		Generation: func(ctx context.Context, session identity.Session, wid string, fn func(billing.GenerationSettlementStore) error) error {
			return auth.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error { return fn(New(tx)) })
		},
		Refund: func(ctx context.Context, session identity.Session, wid string, fn func(billing.SettlementRefundStore) error) error {
			return auth.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error { return fn(New(tx)) })
		},
	}
}

var _ billing.GenerationSettlementStore = (*Store)(nil)
var _ billing.SettlementRefundStore = (*Store)(nil)

func (s *Store) EnsureWallet(ctx context.Context, wid string) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_wallets(id,workspace_id) VALUES($1,$2) ON CONFLICT(workspace_id) DO NOTHING`, kernel.NewID(), wid)
	return err
}
func (s *Store) LockWallet(ctx context.Context, wid string) error {
	var id string
	return s.tx.QueryRowContext(ctx, `SELECT id::text FROM billing_wallets WHERE workspace_id=$1 FOR UPDATE`, wid).Scan(&id)
}
func (s *Store) ReadBalance(ctx context.Context, wid string) (billing.Balance, error) {
	var out billing.Balance
	err := s.tx.QueryRowContext(ctx, `SELECT available,reserved,refund_reserved FROM billing_wallets WHERE workspace_id=$1`, wid).Scan(&out.Available, &out.Reserved, &out.RefundReserved)
	return out, err
}
func (s *Store) ChangeWallet(ctx context.Context, wid string, e billing.LedgerEvent) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE billing_wallets SET available=available+$1,reserved=reserved+$2,refund_reserved=refund_reserved+$3 WHERE workspace_id=$4 AND available+$1>=0 AND reserved+$2>=0 AND refund_reserved+$3>=0`, e.AvailableDelta, e.ReservedDelta, e.RefundReservedDelta, wid)
	return requireOne(result, err)
}
func (s *Store) FindLedger(ctx context.Context, key string) (billing.LedgerReceipt, bool, error) {
	var out billing.LedgerReceipt
	var reservation, lot sql.NullString
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,workspace_id::text,kind,amount,reservation_id::text,grant_lot_id::text FROM billing_ledger WHERE business_key=$1`, key).Scan(&out.ID, &out.WorkspaceID, &out.Kind, &out.Amount, &reservation, &lot)
	out.ReservationID = reservation.String
	out.LotID = lot.String
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) FindReservationAction(ctx context.Context, wid, key, reservation string) (int64, bool, error) {
	var amount int64
	err := s.tx.QueryRowContext(ctx, `SELECT amount FROM billing_ledger WHERE business_key=$1 AND workspace_id=$2 AND reservation_id=$3`, key, wid, reservation).Scan(&amount)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return amount, err == nil, err
}
func (s *Store) FindReservation(ctx context.Context, wid, key, kind string) (billing.Reservation, bool, error) {
	var out billing.Reservation
	query := `SELECT id::text,status,amount,kind,billing_unit_id::text FROM billing_reservations WHERE workspace_id=$1 AND business_key=$2`
	args := []any{wid, key}
	if kind != "" {
		query += ` AND kind=$3`
		args = append(args, kind)
	}
	query += ` FOR UPDATE`
	err := s.tx.QueryRowContext(ctx, query, args...).Scan(&out.ID, &out.Status, &out.Amount, &out.Kind, &out.UnitID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) EnsureReservationUnit(ctx context.Context, wid, key, kind string) (string, error) {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_units(id,workspace_id,business_key,scope,quote_snapshot) VALUES($1,$2,$3,jsonb_build_object('reservationKind',$4::text),'{}') ON CONFLICT(business_key) DO NOTHING`, kernel.NewID(), wid, key, kind)
	if err != nil {
		return "", err
	}
	var id string
	err = s.tx.QueryRowContext(ctx, `SELECT id::text FROM billing_units WHERE workspace_id=$1 AND business_key=$2`, wid, key).Scan(&id)
	return id, mapMissing(err)
}
func (s *Store) InsertLot(ctx context.Context, wid, id, kind, key string, amount int64) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_credit_grant_lots(id,workspace_id,source_kind,source_ref,amount,available_amount) VALUES($1,$2,$3,$4,$5,$5)`, id, wid, kind, key, amount)
	return err
}
func (s *Store) InsertReservation(ctx context.Context, wid, key string, row billing.Reservation) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_reservations(id,workspace_id,business_key,kind,amount,status,billing_unit_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, row.ID, wid, key, row.Kind, row.Amount, row.Status, row.UnitID)
	return err
}
func (s *Store) ReadAvailableLots(ctx context.Context, wid string) ([]billing.CreditLot, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT id,available_amount FROM billing_credit_grant_lots WHERE workspace_id=$1 AND available_amount>0 ORDER BY created_at,id FOR UPDATE`, wid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []billing.CreditLot{}
	for rows.Next() {
		var row billing.CreditLot
		if err := rows.Scan(&row.ID, &row.Available); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
func (s *Store) InsertAllocation(ctx context.Context, wid, id, lot, reservation string, amount int64) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_credit_allocations(id,workspace_id,grant_lot_id,reservation_id,amount) VALUES($1,$2,$3,$4,$5)`, id, wid, lot, reservation, amount)
	return err
}
func (s *Store) ChangeLotAvailable(ctx context.Context, id string, delta int64) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE billing_credit_grant_lots SET available_amount=available_amount+$1 WHERE id=$2`, delta, id)
	return requireOne(result, err)
}
func (s *Store) ReadAllocations(ctx context.Context, id string) ([]billing.Allocation, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT id,grant_lot_id,amount,settled_amount,released_amount FROM billing_credit_allocations WHERE reservation_id=$1 ORDER BY id FOR UPDATE`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []billing.Allocation{}
	for rows.Next() {
		var row billing.Allocation
		if err := rows.Scan(&row.ID, &row.LotID, &row.Amount, &row.Settled, &row.Released); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
func (s *Store) ChangeAllocation(ctx context.Context, id string, settled, released int64, status string) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE billing_credit_allocations SET settled_amount=settled_amount+$1,released_amount=released_amount+$2,status=$3 WHERE id=$4`, settled, released, status, id)
	return requireOne(result, err)
}
func (s *Store) AllocationRemainder(ctx context.Context, id string) (int64, error) {
	var amount int64
	err := s.tx.QueryRowContext(ctx, `SELECT COALESCE(sum(amount-settled_amount-released_amount),0) FROM billing_credit_allocations WHERE reservation_id=$1`, id).Scan(&amount)
	return amount, err
}
func (s *Store) SetReservationStatus(ctx context.Context, id, status string) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE billing_reservations SET status=$1 WHERE id=$2`, status, id)
	return requireOne(result, err)
}
func (s *Store) appendLedgerEvent(ctx context.Context, wid string, row billing.LedgerWrite) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_transaction_groups(id,workspace_id,transaction_ref) VALUES($1,$2,billing_current_transaction_ref()) ON CONFLICT(workspace_id,transaction_ref) DO NOTHING`, kernel.NewID(), wid)
	if err != nil {
		return err
	}
	var group string
	if err := s.tx.QueryRowContext(ctx, `SELECT id::text FROM billing_transaction_groups WHERE workspace_id=$1 AND transaction_ref=billing_current_transaction_ref()`, wid).Scan(&group); err != nil {
		return err
	}
	var unit any
	if row.ReservationID != "" {
		var id string
		if err := s.tx.QueryRowContext(ctx, `SELECT billing_unit_id::text FROM billing_reservations WHERE workspace_id=$1 AND id=$2`, wid, row.ReservationID).Scan(&id); err != nil {
			return err
		}
		unit = id
	}
	e := row.Event
	_, err = s.tx.ExecContext(ctx, `INSERT INTO billing_ledger(id,workspace_id,business_key,kind,available_delta,reserved_delta,refund_reserved_delta,amount,transaction_group_id,billing_unit_id,reservation_id,grant_lot_id,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,'')::uuid,NULLIF($12,'')::uuid,$13)`, row.ID, wid, row.Key, e.Kind, e.AvailableDelta, e.ReservedDelta, e.RefundReservedDelta, e.Amount, group, unit, row.ReservationID, row.LotID, row.At)
	return err
}
func (s *Store) AppendLedger(ctx context.Context, wid string, row billing.LedgerWrite) error {
	err := s.appendLedgerEvent(ctx, wid, row)
	if err != nil || row.ReservationID == "" {
		return err
	}

	column, ok := map[string]string{"reserved": "amount", "settled": "settled_amount", "released": "released_amount"}[row.AllocationAction]
	if !ok {
		return kernel.ErrInvalid
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO billing_ledger_allocations(ledger_id,workspace_id,reservation_id,allocation_id,amount) SELECT $1,workspace_id,reservation_id,id,`+column+` FROM billing_credit_allocations WHERE reservation_id=$2 AND `+column+`>0`, row.ID, row.ReservationID)
	return err
}
func (s *Store) InsertQuote(ctx context.Context, wid string, row billing.QuoteRecord) (bool, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO billing_units(id,workspace_id,business_key,scope,quote_snapshot,status,quote_status,expires_at,created_at) VALUES($1,$2,$3,$4,$5,'open','open',$6,clock_timestamp()) ON CONFLICT(business_key) DO NOTHING`, row.ID, wid, row.Key, []byte(row.Scope), []byte(row.Snapshot), row.ExpiresAt)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}
func (s *Store) ReadQuote(ctx context.Context, wid, id string, lock bool) (billing.QuoteRecord, error) {
	var out billing.QuoteRecord
	var expiry sql.NullTime
	query := `SELECT id::text,workspace_id::text,business_key,quote_status,expires_at,scope,quote_snapshot FROM billing_units WHERE workspace_id=$1 AND business_key=$2`
	if lock {
		query += ` FOR UPDATE`
	}
	err := s.tx.QueryRowContext(ctx, query, wid, "quote:"+id).Scan(&out.ID, &out.WorkspaceID, &out.Key, &out.Status, &expiry, &out.Scope, &out.Snapshot)
	if expiry.Valid {
		stamp := expiry.Time.UTC()
		out.ExpiresAt = &stamp
	}
	return out, mapMissing(err)
}
func (s *Store) FindQuote(ctx context.Context, id string) (billing.QuoteRecord, bool, error) {
	var out billing.QuoteRecord
	err := s.tx.QueryRowContext(ctx, `SELECT workspace_id::text,quote_snapshot FROM billing_units WHERE business_key=$1`, "quote:"+id).Scan(&out.WorkspaceID, &out.Snapshot)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) QuoteMatches(ctx context.Context, wid, id string, scope, snapshot json.RawMessage) (bool, error) {
	var out bool
	err := s.tx.QueryRowContext(ctx, `SELECT scope=$3::jsonb AND quote_snapshot=$4::jsonb FROM billing_units WHERE workspace_id=$1 AND business_key=$2`, wid, "quote:"+id, []byte(scope), []byte(snapshot)).Scan(&out)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return out, err
}
func (s *Store) ConfirmQuote(ctx context.Context, id string) error {
	result, err := s.tx.ExecContext(ctx, `UPDATE billing_units SET quote_status='confirmed' WHERE id=$1`, id)
	return requireOne(result, err)
}

func (s *Store) LockQuoteIntent(ctx context.Context, wid, confirmation string) (string, error) {
	if _, err := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "billing-intent:"+wid+":"+confirmation); err != nil {
		return "", err
	}
	var unit string
	err := s.tx.QueryRowContext(ctx, `SELECT id::text FROM billing_units WHERE workspace_id=$1 AND quote_snapshot->>'confirmationId'=$2 AND quote_status='confirmed'`, wid, confirmation).Scan(&unit)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return unit, err
}
func (s *Store) InsertDispatch(ctx context.Context, wid, key, id string) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_dispatch_outbox(id,workspace_id,business_key,unit_id) VALUES($1,$2,$3,$4) ON CONFLICT(business_key) DO NOTHING`, kernel.NewID(), wid, key, id)
	return err
}
func requireOne(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return kernel.ErrConflict
	}
	return nil
}
func mapMissing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return kernel.ErrNotFound
	}
	return err
}

var _ billing.Store = (*Store)(nil)
