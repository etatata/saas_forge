package billingstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
)

func (s *Store) FindCostEventByID(ctx context.Context, wid, id string) (billing.CostEvent, bool, error) {
	var event billing.CostEvent
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document FROM billing_cost_events WHERE workspace_id=$1 AND id=$2`, wid, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return event, false, nil
	}
	if err != nil {
		return event, false, err
	}
	if json.Unmarshal(raw, &event) != nil {
		return event, false, kernel.ErrConflict
	}
	return event, true, nil
}
func (s *Store) ReadCostRevision(ctx context.Context, wid, event string, revision int64) (billing.CostRevision, bool, error) {
	var receipt billing.CostReceipt
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document FROM billing_cost_revisions WHERE workspace_id=$1 AND event_id=$2 AND revision=$3`, wid, event, revision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return receipt.CostRevision, false, nil
	}
	if err != nil {
		return receipt.CostRevision, false, err
	}
	if json.Unmarshal(raw, &receipt) != nil {
		return receipt.CostRevision, false, kernel.ErrConflict
	}
	return receipt.CostRevision, true, nil
}
func (s *Store) CurrentCostAllocation(ctx context.Context, wid, event string) (billing.CostAllocationReceipt, bool, error) {
	var receipt billing.CostAllocationReceipt
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT a.document FROM billing_cost_allocation_heads h JOIN billing_cost_allocations a ON a.workspace_id=h.workspace_id AND a.event_id=h.event_id AND a.id=h.receipt_id WHERE h.workspace_id=$1 AND h.event_id=$2`, wid, event).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return receipt, false, nil
	}
	if err != nil {
		return receipt, false, err
	}
	if json.Unmarshal(raw, &receipt) != nil {
		return receipt, false, kernel.ErrConflict
	}
	return receipt, true, nil
}
func (s *Store) FindCostAllocationAction(ctx context.Context, id string) (billing.CostAllocationAction, bool, error) {
	var action billing.CostAllocationAction
	var command, receipt []byte
	err := s.tx.QueryRowContext(ctx, `SELECT x.command,a.document FROM billing_cost_allocation_actions x JOIN billing_cost_allocations a ON a.workspace_id=x.workspace_id AND a.event_id=x.event_id AND a.id=x.receipt_id WHERE x.id=$1`, id).Scan(&command, &receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return action, false, nil
	}
	if err != nil {
		return action, false, err
	}
	if json.Unmarshal(command, &action.Command) != nil || json.Unmarshal(receipt, &action.Receipt) != nil {
		return action, false, kernel.ErrConflict
	}
	return action, true, nil
}
func (s *Store) FindCostAllocationEvidence(ctx context.Context, wid, event, evidence string) (billing.CostAllocationReceipt, bool, error) {
	var receipt billing.CostAllocationReceipt
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document FROM billing_cost_allocations WHERE workspace_id=$1 AND event_id=$2 AND evidence_id=$3`, wid, event, evidence).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return receipt, false, nil
	}
	if err != nil {
		return receipt, false, err
	}
	if json.Unmarshal(raw, &receipt) != nil {
		return receipt, false, kernel.ErrConflict
	}
	return receipt, true, nil
}
func (s *Store) AppendCostAllocation(ctx context.Context, r billing.CostAllocationReceipt, expected int64) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	wid, event := r.Event.Origin.WorkspaceID, r.Event.ID
	result, err := s.tx.ExecContext(ctx, `INSERT INTO billing_cost_allocations(id,workspace_id,event_id,version,cost_revision,currency,total_amount,unallocated_amount,evidence_id,policy_ref,reason_code,recorded_at,document) SELECT $1,$2,$3,$4,$5,$6,c.actual_amount,$7,$8,$9,$10,$11,$12 FROM billing_cost_revisions c WHERE c.workspace_id=$2 AND c.event_id=$3 AND c.revision=$5 AND c.currency=$6 AND c.actual_amount IS NOT NULL`, r.ID, wid, event, r.Version, r.CostRevision, r.Currency, r.Unallocated, r.EvidenceID, r.PolicyRef, r.ReasonCode, r.RecordedAt, raw)
	if err := requireOne(result, err); err != nil {
		return costError(err)
	}
	for _, share := range r.Shares {
		if _, err := s.tx.ExecContext(ctx, `INSERT INTO billing_cost_allocation_shares(workspace_id,event_id,allocation_id,unit_id,task_id,amount) VALUES($1,$2,$3,$4,$5,$6)`, wid, event, r.ID, share.UnitID, share.TaskID, share.Amount); err != nil {
			return costError(err)
		}
	}
	if expected == 0 {
		result, err = s.tx.ExecContext(ctx, `INSERT INTO billing_cost_allocation_heads(workspace_id,event_id,version,receipt_id) VALUES($1,$2,$3,$4)`, wid, event, r.Version, r.ID)
	} else {
		result, err = s.tx.ExecContext(ctx, `UPDATE billing_cost_allocation_heads SET version=$3,receipt_id=$4 WHERE workspace_id=$1 AND event_id=$2 AND version=$5`, wid, event, r.Version, r.ID, expected)
	}
	return costError(requireOne(result, err))
}
func (s *Store) SaveCostAllocationAction(ctx context.Context, a billing.CostAllocationAction) error {
	raw, err := json.Marshal(a.Command)
	if err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO billing_cost_allocation_actions(id,workspace_id,event_id,receipt_id,command) VALUES($1,$2,$3,$4,$5)`, a.Command.ActionID, a.Command.WorkspaceID, a.Command.EventID, a.Receipt.ID, raw)
	return costError(err)
}

var _ billing.CostAllocationStore = (*Store)(nil)
