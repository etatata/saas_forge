package billingstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"strings"
)

func (s *Store) ReadMarketingBudget(ctx context.Context, wid, task string, lock bool) (billing.MarketingBudget, bool, error) {
	var b billing.MarketingBudget
	var raw []byte
	q := `SELECT document FROM billing_marketing_budgets WHERE workspace_id=$1 AND video_task_id=$2`
	if lock {
		q += " FOR UPDATE"
	}
	e := s.tx.QueryRowContext(ctx, q, wid, task).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return b, false, nil
	}
	if e != nil {
		return b, false, e
	}
	e = json.Unmarshal(raw, &b)
	return b, e == nil, e
}
func (s *Store) InsertMarketingBudget(ctx context.Context, b billing.MarketingBudget) error {
	raw, e := json.Marshal(b)
	if e != nil {
		return e
	}
	_, e = s.tx.ExecContext(ctx, `INSERT INTO billing_marketing_budgets(id,workspace_id,project_id,video_task_id,base_unit_id,source_revision,source_digest,revision,max_credits,document) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, b.ID, b.WorkspaceID, b.ProjectID, b.VideoTaskID, b.BaseUnitID, b.SourceRevision, b.SourceDigest, b.Revision, b.MaxCredits, raw)
	return e
}
func (s *Store) UpdateMarketingBudget(ctx context.Context, b billing.MarketingBudget, expected string) error {
	raw, e := json.Marshal(b)
	if e != nil {
		return e
	}
	result, e := s.tx.ExecContext(ctx, `UPDATE billing_marketing_budgets SET revision=$1,max_credits=$2,document=$3 WHERE workspace_id=$4 AND id=$5 AND revision=$6`, b.Revision, b.MaxCredits, raw, b.WorkspaceID, b.ID, expected)
	if e != nil {
		return e
	}
	n, e := result.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return kernel.ErrConflict
	}
	return nil
}
func (s *Store) InsertBudgetGrant(ctx context.Context, wid, budget, unit string) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO billing_marketing_grants(workspace_id,budget_id,unit_id,credits) SELECT workspace_id,$2,id,(quote_snapshot->>'maxCredits')::bigint FROM billing_units WHERE workspace_id=$1 AND id=$3 AND quote_status='confirmed'`, wid, budget, unit)
	return e
}
func (s *Store) HasBudgetGrant(ctx context.Context, wid, budget, unit string) (bool, error) {
	var yes bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_marketing_grants WHERE workspace_id=$1 AND budget_id=$2 AND unit_id=$3)`, wid, budget, unit).Scan(&yes)
	return yes, e
}

var _ billing.MarketingBudgetStore = (*Store)(nil)

func (s *Store) ListMarketingBudgets(ctx context.Context, wid, project string) ([]billing.MarketingBudget, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT document FROM billing_marketing_budgets WHERE workspace_id=$1 AND project_id=$2 ORDER BY (document->>'createdAt') DESC,id DESC LIMIT 50`, wid, project)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []billing.MarketingBudget{}
	for rows.Next() {
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		var b billing.MarketingBudget
		if e = json.Unmarshal(raw, &b); e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// The wallet lock serializes consumption with increment confirmation. Order
// by the increment's previous budget revision, never confirmation clock time.
func (s *Store) ReadMarketingSettlementGrants(ctx context.Context, wid, unit string) (billing.MarketingBudget, []billing.MarketingSettlementGrant, error) {
	var budget billing.MarketingBudget
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document FROM billing_marketing_budgets WHERE workspace_id=$1 AND base_unit_id=$2`, wid, unit).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return budget, nil, nil
	}
	if err != nil {
		return budget, nil, err
	}
	if err = json.Unmarshal(raw, &budget); err != nil {
		return budget, nil, err
	}
	rows, err := s.tx.QueryContext(ctx, `SELECT g.unit_id::text,u.business_key,g.credits
 FROM billing_marketing_grants g JOIN billing_units u ON u.workspace_id=g.workspace_id AND u.id=g.unit_id
 WHERE g.workspace_id=$1 AND g.budget_id=$2
 ORDER BY g.unit_id<>$3,length(u.scope->>'budgetRevision'),u.scope->>'budgetRevision',g.unit_id`, wid, budget.ID, unit)
	if err != nil {
		return budget, nil, err
	}
	defer rows.Close()
	var grants []billing.MarketingSettlementGrant
	for rows.Next() {
		var grant billing.MarketingSettlementGrant
		if err = rows.Scan(&grant.UnitID, &grant.QuoteID, &grant.Credits); err != nil {
			return budget, nil, err
		}
		var ok bool
		if grant.QuoteID, ok = strings.CutPrefix(grant.QuoteID, "quote:"); !ok {
			return budget, nil, kernel.ErrConflict
		}
		grants = append(grants, grant)
	}
	if len(grants) == 0 {
		return budget, nil, kernel.ErrConflict
	}
	return budget, grants, rows.Err()
}

func (s *Store) RequiresScopedGenerationSettlement(ctx context.Context, wid, unit string) (bool, error) {
	var exists bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_marketing_grants WHERE workspace_id=$1 AND unit_id=$2)
 OR EXISTS(SELECT 1 FROM billing_units WHERE workspace_id=$1 AND id=$2 AND scope->>'kind'=$3)`, wid, unit, billing.TaskWaitRecoveryQuoteKind).Scan(&exists)
	return exists, err
}
