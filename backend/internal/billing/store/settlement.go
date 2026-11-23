package billingstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
)

func (s *Store) ReadSettlementHistory(ctx context.Context, wid, unit, line string) ([]billing.SettlementReceipt, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT document FROM billing_settlement_actions WHERE workspace_id=$1 AND unit_id=$2 AND ($3='' OR line_key=$3) ORDER BY created_at,id LIMIT 100001`, wid, unit, line)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []billing.SettlementReceipt{}
	for rows.Next() {
		var raw []byte
		var r billing.SettlementReceipt
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &r); e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	if len(out) > 100000 {
		return nil, kernel.ErrConflict
	}
	return out, rows.Err()
}
func (s *Store) ReadSettlementAction(ctx context.Context, wid, id string) (billing.SettlementReceipt, bool, error) {
	var raw []byte
	var out billing.SettlementReceipt
	e := s.tx.QueryRowContext(ctx, `SELECT document FROM billing_settlement_actions WHERE workspace_id=$1 AND id=$2`, wid, id).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return out, false, nil
	}
	if e != nil {
		return out, false, e
	}
	e = json.Unmarshal(raw, &out)
	return out, e == nil, e
}
func (s *Store) InsertSettlementAction(ctx context.Context, wid string, r billing.SettlementReceipt) error {
	raw, e := json.Marshal(r)
	if e != nil {
		return e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO billing_settlement_actions(id,workspace_id,unit_id,reservation_id,line_key,kind,charged,released,returned,charge_ledger_id,release_ledger_id,return_ledger_id,document,created_at,waived_credits) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,NULLIF($11,'')::uuid,NULLIF($12,'')::uuid,$13,$14,$15)`, r.ActionID, wid, r.UnitID, r.ReservationID, r.LineKey, r.Fact.Kind, r.Charged, r.Released, r.Returned, r.ChargeLedgerID, r.ReleaseLedgerID, r.ReturnLedgerID, raw, r.CreatedAt, r.WaivedCredits)
	if e != nil {
		return e
	}
	for _, posting := range r.GrantPostings {
		result, err := s.tx.ExecContext(ctx, `INSERT INTO billing_settlement_grant_postings(workspace_id,action_id,budget_id,unit_id,reservation_id,ledger_id,amount)
 SELECT workspace_id,$2,id,$4,$5,$6,$7 FROM billing_marketing_budgets WHERE workspace_id=$1 AND base_unit_id=$3`, wid, r.ActionID, r.UnitID, posting.UnitID, posting.ReservationID, posting.LedgerID, posting.Amount)
		if e = requireOne(result, err); e != nil {
			return e
		}
	}
	return e
}
func (s *Store) AppendSettlementLedger(ctx context.Context, wid string, row billing.LedgerWrite, posts []billing.SettlementPosting) error {
	if e := s.appendLedgerEvent(ctx, wid, row); e != nil {
		return e
	}
	for _, p := range posts {
		if _, e := s.tx.ExecContext(ctx, `INSERT INTO billing_ledger_allocations(ledger_id,workspace_id,reservation_id,allocation_id,amount) VALUES($1,$2,$3,$4,$5)`, row.ID, wid, row.ReservationID, p.AllocationID, p.Amount); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) ReadSettlementPostings(ctx context.Context, wid, ledger string) ([]billing.SettlementPosting, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT p.allocation_id::text,a.grant_lot_id::text,p.amount,COALESCE((SELECT sum(amount) FROM billing_consumption_returns WHERE original_ledger_id=p.ledger_id AND allocation_id=p.allocation_id),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id JOIN billing_credit_allocations a ON a.id=p.allocation_id WHERE p.workspace_id=$1 AND p.ledger_id=$2 AND l.kind='generation_settle' ORDER BY p.allocation_id`, wid, ledger)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []billing.SettlementPosting{}
	for rows.Next() {
		var p billing.SettlementPosting
		if e = rows.Scan(&p.AllocationID, &p.LotID, &p.Amount, &p.Returned); e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func (s *Store) ReturnAllocation(ctx context.Context, id string, amount int64) error {
	r, e := s.tx.ExecContext(ctx, `UPDATE billing_credit_allocations SET returned_amount=returned_amount+$1 WHERE id=$2 AND $1>0 AND returned_amount+$1<=settled_amount`, amount, id)
	return requireOne(r, e)
}
func (s *Store) LinkSettlementReturn(ctx context.Context, wid, refund, original string, posts []billing.SettlementPosting) error {
	for _, p := range posts {
		_, e := s.tx.ExecContext(ctx, `INSERT INTO billing_consumption_returns(workspace_id,refund_ledger_id,original_ledger_id,reservation_id,allocation_id,amount) SELECT $1,$2,$3,reservation_id,$4,$5 FROM billing_ledger WHERE workspace_id=$1 AND id=$2`, wid, refund, original, p.AllocationID, p.Amount)
		if e != nil {
			return e
		}
	}
	return nil
}

var _ billing.SettlementStore = (*Store)(nil)

func (s *Store) ReadRepairUsage(ctx context.Context, wid, scope, capability string) (int, error) {
	var n int
	e := s.tx.QueryRowContext(ctx, `SELECT count(*) FROM billing_settlement_actions b JOIN billing_units u ON u.workspace_id=b.workspace_id AND u.id=b.unit_id WHERE b.workspace_id=$1 AND b.kind='repair' AND b.document->'Fact'->>'RepairScopeID'=$2 AND EXISTS(SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') l WHERE l->>'key'=b.line_key AND l->>'capabilityCode'=$3)`, wid, scope, capability).Scan(&n)
	return n, e
}

func (s *Store) ReadSettlementProof(ctx context.Context, wid, proof string) (billing.SettlementReceipt, bool, error) {
	var raw []byte
	var out billing.SettlementReceipt
	e := s.tx.QueryRowContext(ctx, `SELECT document FROM billing_settlement_actions WHERE workspace_id=$1 AND document->'Fact'->>'ProofID'=$2`, wid, proof).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return out, false, nil
	}
	if e != nil {
		return out, false, e
	}
	e = json.Unmarshal(raw, &out)
	return out, e == nil, e
}
