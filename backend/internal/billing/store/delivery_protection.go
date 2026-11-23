package billingstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"time"
)

func (s *Store) DBNow(ctx context.Context) (time.Time, error) {
	var at time.Time
	e := s.tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&at)
	return at.UTC(), e
}
func scanPending(row interface{ Scan(...any) error }) (billing.PendingDelivery, bool, error) {
	var p billing.PendingDelivery
	var raw []byte
	var state string
	var sequence int64
	e := row.Scan(&raw, &state, &sequence)
	if errors.Is(e, sql.ErrNoRows) {
		return p, false, nil
	}
	if e != nil {
		return p, false, e
	}
	if e = json.Unmarshal(raw, &p); e != nil {
		return p, false, e
	}
	p.State = state
	p.Sequence = sequence
	return p, true, nil
}
func (s *Store) FindDeliveryProof(ctx context.Context, wid, proof string) (billing.PendingDelivery, bool, error) {
	return scanPending(s.tx.QueryRowContext(ctx, `SELECT document,state,sequence FROM billing_pending_delivery_units WHERE workspace_id=$1 AND proof_id=$2`, wid, proof))
}
func (s *Store) InsertPendingDelivery(ctx context.Context, wid string, p billing.PendingDelivery, posts []billing.SettlementPosting) (billing.PendingDelivery, error) {
	raw, e := json.Marshal(p)
	if e != nil {
		return p, e
	}
	e = s.tx.QueryRowContext(ctx, `INSERT INTO billing_pending_delivery_units(id,workspace_id,unit_id,reservation_id,line_key,proof_id,logical_unit_id,original_action_id,state,amount,document,created_at,deadline) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING sequence`, p.ID, wid, p.UnitID, p.ReservationID, p.LineKey, p.Expected.Fact.ProofID, p.Expected.Fact.LogicalUnitID, p.OriginalActionID, p.State, p.Expected.Charged, raw, p.CreatedAt, p.Deadline).Scan(&p.Sequence)
	if e != nil {
		return p, e
	}
	for _, a := range posts {
		_, e = s.tx.ExecContext(ctx, `INSERT INTO billing_pending_delivery_allocations(workspace_id,protection_id,reservation_id,allocation_id,amount) VALUES($1,$2,$3,$4,$5)`, wid, p.ID, a.ReservationID, a.AllocationID, a.Amount)
		if e != nil {
			return p, e
		}
	}
	return p, nil
}
func (s *Store) PendingDeliveriesForLine(ctx context.Context, wid, unit, line string) ([]billing.PendingDelivery, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT document,state,sequence FROM billing_pending_delivery_units WHERE workspace_id=$1 AND unit_id=$2 AND line_key=$3 AND state='pending' ORDER BY sequence LIMIT 10001`, wid, unit, line)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []billing.PendingDelivery{}
	for rows.Next() {
		p, _, e := scanPending(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	if len(out) > 10000 {
		return nil, kernel.ErrConflict
	}
	return out, rows.Err()
}
func (s *Store) BindDeliveryResource(ctx context.Context, wid, id string, r billing.DeliveryResource) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO billing_delivery_resource_bindings(workspace_id,protection_id,work_version_id,file_id,file_version_id,file_sha256) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(workspace_id,protection_id,work_version_id) DO NOTHING`, wid, id, r.WorkVersionID, r.FileID, r.FileVersionID, r.SHA256)
	if e != nil {
		return e
	}
	ok, e := s.HasDeliveryResource(ctx, wid, id, r)
	if e != nil {
		return e
	}
	if !ok {
		return kernel.ErrConflict
	}
	return nil
}
func (s *Store) HasDeliveryResource(ctx context.Context, wid, id string, r billing.DeliveryResource) (bool, error) {
	var ok bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_delivery_resource_bindings WHERE workspace_id=$1 AND protection_id=$2 AND work_version_id=$3 AND file_id=$4 AND file_version_id=$5 AND file_sha256=$6)`, wid, id, r.WorkVersionID, r.FileID, r.FileVersionID, r.SHA256).Scan(&ok)
	return ok, e
}
func (s *Store) ProtectedPostings(ctx context.Context, wid, proof string) ([]billing.SettlementPosting, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT h.allocation_id::text,a.grant_lot_id::text,h.reservation_id::text,h.amount FROM billing_pending_delivery_units p JOIN billing_pending_delivery_allocations h ON h.protection_id=p.id JOIN billing_credit_allocations a ON a.id=h.allocation_id WHERE p.workspace_id=$1 AND p.proof_id=$2 AND p.state='pending' ORDER BY h.allocation_id`, wid, proof)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []billing.SettlementPosting{}
	for rows.Next() {
		var p billing.SettlementPosting
		if e = rows.Scan(&p.AllocationID, &p.LotID, &p.ReservationID, &p.Amount); e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func (s *Store) BlockedAllocations(ctx context.Context, reservation, allowProof string) (map[string]int64, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT h.allocation_id::text,sum(h.amount) FROM billing_pending_delivery_allocations h JOIN billing_pending_delivery_units p ON p.id=h.protection_id WHERE h.reservation_id=$1 AND p.state='pending' AND p.proof_id::text<>$2 GROUP BY h.allocation_id`, reservation, allowProof)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var n int64
		if e = rows.Scan(&id, &n); e != nil {
			return nil, e
		}
		out[id] = n
	}
	return out, rows.Err()
}
func (s *Store) HasReservationProtection(ctx context.Context, reservation string) (bool, error) {
	var ok bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_pending_delivery_units WHERE reservation_id=$1 AND state='pending')
 OR EXISTS(SELECT 1 FROM billing_pending_delivery_allocations a JOIN billing_pending_delivery_units p ON p.id=a.protection_id WHERE a.reservation_id=$1 AND p.state='pending')`, reservation).Scan(&ok)
	return ok, e
}
func (s *Store) SetDeliveryState(ctx context.Context, wid, id, state string) error {
	r, e := s.tx.ExecContext(ctx, `UPDATE billing_pending_delivery_units SET state=$3 WHERE workspace_id=$1 AND id=$2 AND state='pending'`, wid, id, state)
	return requireOne(r, e)
}
func (s *Store) AppendDeliveryClosure(ctx context.Context, wid string, p billing.PendingDelivery, action string, a billing.DeliveryClosureEvidence, at time.Time) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO billing_delivery_closures(id,workspace_id,protection_id,actor_id,proof_id,policy_version,closed_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, action, wid, p.ID, a.ActorID, a.ProofID, a.PolicyVersion, at)
	return e
}

var _ billing.DeliveryProtectionStore = (*Store)(nil)

func (s *Store) FindClosedDeliveryLogical(ctx context.Context, wid, unit, line, logical string) (bool, error) {
	var found bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_pending_delivery_units WHERE workspace_id=$1 AND unit_id=$2 AND line_key=$3 AND logical_unit_id::text=$4 AND state='closed')`, wid, unit, line, logical).Scan(&found)
	return found, e
}

func (s *Store) ReadSettlementActionIdentity(ctx context.Context, action string) (billing.SettlementActionIdentity, bool, error) {
	var out billing.SettlementActionIdentity
	e := s.tx.QueryRowContext(ctx, `SELECT id::text,workspace_id::text,unit_id::text,line_key,proof_id::text FROM billing_settlement_action_identities WHERE id=$1`, action).Scan(&out.ActionID, &out.WorkspaceID, &out.UnitID, &out.LineKey, &out.ProofID)
	if errors.Is(e, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, e == nil, e
}
