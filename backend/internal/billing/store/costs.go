package billingstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"github.com/jackc/pgx/v5/pgconn"
)

func costError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "23503" || pg.Code == "23514") {
		return fmt.Errorf("%w: %w", kernel.ErrConflict, err)
	}
	return err
}
func (s *Store) CostNow(ctx context.Context) (time.Time, error) { return s.DBNow(ctx) }
func (s *Store) LockCostIdentity(ctx context.Context, o billing.CostOrigin, external string) error {
	keys := [][]string{{"source", o.SourceKind, o.SourceID, o.Component}, {"request", o.Provider, o.AccountRef, o.Region, o.RequestKey, o.Component}}
	if external != "" {
		keys = append(keys, []string{"external", o.Provider, o.AccountRef, o.Region, external, o.Component})
	}
	encoded := make([]string, 0, len(keys))
	for _, key := range keys {
		b, _ := json.Marshal(key)
		encoded = append(encoded, string(b))
	}
	slices.Sort(encoded)
	for _, key := range encoded {
		if _, err := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "billing-cost:"+key); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) FindCostEvent(ctx context.Context, o billing.CostOrigin) (billing.CostEvent, bool, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT document FROM billing_cost_events WHERE (source_kind=$1 AND source_id=$2 AND component=$3) OR (provider=$4 AND account_ref=$5 AND region=$6 AND request_key=$7 AND component=$3)`, o.SourceKind, o.SourceID, o.Component, o.Provider, o.AccountRef, o.Region, o.RequestKey)
	if err != nil {
		return billing.CostEvent{}, false, err
	}
	defer rows.Close()
	var event billing.CostEvent
	found := false
	for rows.Next() {
		var raw []byte
		if rows.Scan(&raw) != nil || json.Unmarshal(raw, &event) != nil || found {
			return billing.CostEvent{}, false, kernel.ErrConflict
		}
		found = true
	}
	return event, found, rows.Err()
}
func (s *Store) FindExternalCost(ctx context.Context, o billing.CostOrigin, external string) (billing.CostEvent, bool, error) {
	var event billing.CostEvent
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT e.document FROM billing_cost_external_ids x JOIN billing_cost_events e ON e.workspace_id=x.workspace_id AND e.id=x.event_id WHERE x.provider=$1 AND x.account_ref=$2 AND x.region=$3 AND x.external_id=$4 AND x.component=$5`, o.Provider, o.AccountRef, o.Region, external, o.Component).Scan(&raw)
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
func (s *Store) InsertCostEvent(ctx context.Context, e billing.CostEvent) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	o := e.Origin
	_, err = s.tx.ExecContext(ctx, `INSERT INTO billing_cost_events(id,workspace_id,source_kind,source_id,unit_id,provider,account_ref,region,request_key,component,occurred_at,created_at,document) VALUES($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10,$11,$12,$13)`, e.ID, o.WorkspaceID, o.SourceKind, o.SourceID, o.UnitID, o.Provider, o.AccountRef, o.Region, o.RequestKey, o.Component, o.OccurredAt, e.CreatedAt, b)
	return costError(err)
}
func (s *Store) BindCostExternal(ctx context.Context, e billing.CostEvent, external string, at time.Time) error {
	o := e.Origin
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_cost_external_ids(workspace_id,event_id,provider,account_ref,region,component,external_id,observed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(workspace_id,event_id) DO NOTHING`, o.WorkspaceID, e.ID, o.Provider, o.AccountRef, o.Region, o.Component, external, at)
	if err != nil {
		return costError(err)
	}
	var got string
	if err := s.tx.QueryRowContext(ctx, `SELECT external_id FROM billing_cost_external_ids WHERE workspace_id=$1 AND event_id=$2`, o.WorkspaceID, e.ID).Scan(&got); err != nil {
		return err
	}
	if got != external {
		return kernel.ErrConflict
	}
	return nil
}
func (s *Store) FindCostAction(ctx context.Context, id string) (billing.CostActionRecord, bool, error) {
	var action billing.CostActionRecord
	var command, receipt []byte
	err := s.tx.QueryRowContext(ctx, `SELECT a.command,r.document FROM billing_cost_actions a JOIN billing_cost_revisions r ON r.workspace_id=a.workspace_id AND r.event_id=a.event_id AND r.id=a.receipt_id WHERE a.id=$1`, id).Scan(&command, &receipt)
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
func (s *Store) FindCostEvidence(ctx context.Context, o billing.CostOrigin, evidence string) (billing.CostReceipt, bool, error) {
	var r billing.CostReceipt
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT r.document FROM billing_cost_revisions r JOIN billing_cost_events e ON e.workspace_id=r.workspace_id AND e.id=r.event_id WHERE e.workspace_id=$1 AND e.source_kind=$2 AND e.source_id=$3 AND e.component=$4 AND r.evidence_id=$5`, o.WorkspaceID, o.SourceKind, o.SourceID, o.Component, evidence).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, err
	}
	if json.Unmarshal(raw, &r) != nil {
		return r, false, kernel.ErrConflict
	}
	return r, true, nil
}
func (s *Store) CurrentCostRevision(ctx context.Context, wid, event string) (billing.CostRevision, bool, error) {
	var r billing.CostReceipt
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT r.document FROM billing_cost_heads h JOIN billing_cost_revisions r ON r.workspace_id=h.workspace_id AND r.event_id=h.event_id AND r.id=h.receipt_id WHERE h.workspace_id=$1 AND h.event_id=$2`, wid, event).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return r.CostRevision, false, nil
	}
	if err != nil {
		return r.CostRevision, false, err
	}
	if json.Unmarshal(raw, &r) != nil {
		return r.CostRevision, false, kernel.ErrConflict
	}
	return r.CostRevision, true, nil
}
func (s *Store) AppendCostReceipt(ctx context.Context, r billing.CostReceipt, expected int64) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	wid, event := r.Event.Origin.WorkspaceID, r.Event.ID
	_, err = s.tx.ExecContext(ctx, `INSERT INTO billing_cost_revisions(id,workspace_id,event_id,revision,kind,state,currency,estimated_amount,actual_amount,free_confirmed,quantity,unit,price_ref,evidence_id,source_ref,occurred_at,policy_ref,previous_currency,previous_actual,delta,reason_code,recorded_at,document) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,NULLIF($18,''),$19,$20,$21,$22,$23)`, r.ID, wid, event, r.Revision, r.Kind, r.State, r.Currency, r.Estimate, r.Actual, r.FreeConfirmed, r.Quantity, r.Unit, r.PriceRef, r.EvidenceID, r.SourceRef, r.OccurredAt, r.PolicyRef, r.PreviousCurrency, r.PreviousActual, r.Delta, r.ReasonCode, r.RecordedAt, b)
	if err != nil {
		return costError(err)
	}
	var result sql.Result
	if expected == 0 {
		result, err = s.tx.ExecContext(ctx, `INSERT INTO billing_cost_heads(workspace_id,event_id,revision,receipt_id) VALUES($1,$2,$3,$4)`, wid, event, r.Revision, r.ID)
	} else {
		result, err = s.tx.ExecContext(ctx, `UPDATE billing_cost_heads SET revision=$3,receipt_id=$4 WHERE workspace_id=$1 AND event_id=$2 AND revision=$5`, wid, event, r.Revision, r.ID, expected)
	}
	return costError(requireOne(result, err))
}
func (s *Store) SaveCostAction(ctx context.Context, a billing.CostActionRecord) error {
	b, err := json.Marshal(a.Command)
	if err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO billing_cost_actions(id,workspace_id,event_id,receipt_id,command) VALUES($1,$2,$3,$4,$5)`, a.Command.ActionID, a.Command.WorkspaceID, a.Receipt.Event.ID, a.Receipt.ID, b)
	return costError(err)
}

var _ billing.CostStore = (*Store)(nil)
