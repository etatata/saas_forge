package billingstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/billing"
)

const marketingRegenerationSelect = `SELECT workspace_id::text,budget_id::text,video_task_id::text,root_job_id::text,
 source_root_job_id::text,source_output_id::text,actor_id::text,action_digest,kind,target_key,
 COALESCE(to_jsonb(billing_marketing_preview_regenerations)->>'funding_unit_id',''),
 COALESCE(to_jsonb(billing_marketing_preview_regenerations)->>'expiry_event_id','') FROM billing_marketing_preview_regenerations`

func scanMarketingRegeneration(row *sql.Row) (billing.MarketingRegeneration, bool, error) {
	var record billing.MarketingRegeneration
	err := row.Scan(&record.WorkspaceID, &record.BudgetID, &record.TaskID, &record.RootJobID,
		&record.SourceRootJobID, &record.SourceOutputID, &record.ActorID, &record.ActionDigest, &record.Kind, &record.TargetKey, &record.FundingUnitID, &record.ExpiryEventID)
	if errors.Is(err, sql.ErrNoRows) {
		return record, false, nil
	}
	return record, err == nil, err
}

func (s *Store) FindMarketingRegenerationAction(ctx context.Context, wid, actor, digest string) (billing.MarketingRegeneration, bool, error) {
	return scanMarketingRegeneration(s.tx.QueryRowContext(ctx, marketingRegenerationSelect+` WHERE workspace_id=$1 AND actor_id=$2 AND action_digest=$3`, wid, actor, digest))
}

func (s *Store) FindMarketingRegenerationScope(ctx context.Context, wid, root string) (billing.MarketingRegeneration, bool, error) {
	return scanMarketingRegeneration(s.tx.QueryRowContext(ctx, marketingRegenerationSelect+` WHERE workspace_id=$1 AND root_job_id=$2`, wid, root))
}

func (s *Store) CountMarketingRegenerations(ctx context.Context, wid, budget, kind, target string) (int64, error) {
	var count int64
	err := s.tx.QueryRowContext(ctx, `SELECT count(*) FROM billing_marketing_preview_regenerations
 WHERE workspace_id=$1 AND budget_id=$2 AND kind=$3 AND target_key=$4 AND funding_unit_id IS NULL`, wid, budget, kind, target).Scan(&count)
	return count, err
}

func (s *Store) InsertMarketingRegeneration(ctx context.Context, a billing.MarketingRegeneration) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_marketing_preview_regenerations(workspace_id,budget_id,video_task_id,
 root_job_id,source_root_job_id,source_output_id,actor_id,action_digest,kind,target_key,funding_unit_id,expiry_event_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,'')::uuid,NULLIF($12,'')::uuid)`,
		a.WorkspaceID, a.BudgetID, a.TaskID, a.RootJobID, a.SourceRootJobID, a.SourceOutputID, a.ActorID, a.ActionDigest, a.Kind, a.TargetKey, a.FundingUnitID, a.ExpiryEventID)
	return err
}
