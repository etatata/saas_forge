// Package store contains AI execution persistence adapters.
package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"saasforge.local/backend/internal/ai/provider"
)

type Querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func ExecuteJob(ctx context.Context, db Querier, registry *provider.Registry, runID string) error {
	_, err := Advance(ctx, db, registry, runID)
	return err
}

// Advance reports whether the queue should poll an accepted prediction again.
func Advance(ctx context.Context, db Querier, registry *provider.Registry, runID string) (bool, error) {
	if db == nil || registry == nil || runID == "" {
		return false, errors.New("AI execution handler is unavailable")
	}
	var key, status, model, upstream string
	var revision int64
	var payload []byte
	err := db.QueryRow(ctx, `
 SELECT p.key,r.input,r.status,coalesce(r.submitted_model,m.model_key,''),coalesce(r.connection_revision,-1),coalesce(r.upstream_request_id,'')
 FROM ai_runs r JOIN ai_providers p ON p.id=r.provider_id
 LEFT JOIN ai_routes route ON route.capability_id=r.capability_id AND route.provider_id=r.provider_id
 LEFT JOIN ai_models m ON m.id=route.model_id AND m.provider_id=r.provider_id
 WHERE r.id=$1::uuid`, runID).Scan(&key, &payload, &status, &model, &revision, &upstream)
	if err != nil {
		return false, err
	}
	if status != "queued" && status != "running" {
		return false, nil
	}
	if model == "" {
		return false, errors.New("AI route model unavailable")
	}
	adapter, rev, err := registry.ForRun(ctx, key, model, revision)
	if err != nil {
		return false, err
	}
	var out provider.Output
	if upstream != "" {
		out, err = adapter.Query(ctx, upstream)
		if err != nil {
			if errors.Is(err, provider.ErrCredentialRejected) {
				_, writeErr := db.Exec(ctx, `UPDATE ai_runs SET status='failed',error_code='historical_credential_rejected',updated_at=now() WHERE id=$1::uuid AND status='running'`, runID)
				return false, writeErr
			}
			return false, err
		}
	} else {
		if status != "queued" {
			return false, errors.New("AI run lacks its upstream receipt")
		}
		tag, err := db.Exec(ctx, `UPDATE ai_runs SET status='submitting',submitted_model=$2,connection_revision=$3,updated_at=now() WHERE id=$1::uuid AND status='queued' AND upstream_request_id IS NULL`, runID, model, rev)
		if err != nil || tag.RowsAffected() != 1 {
			return false, err
		}
		out, err = adapter.Submit(ctx, provider.Input{Model: model, Payload: payload})
		if err != nil || out.ProviderRunID == "" {
			_, writeErr := db.Exec(ctx, `UPDATE ai_runs SET status='failed',error_code='submission_receipt_unavailable',updated_at=now() WHERE id=$1::uuid AND status='submitting'`, runID)
			return false, errors.Join(errors.New("AI submission receipt unavailable"), writeErr)
		}
		upstream = out.ProviderRunID
	}
	pending := out.Status == "running" || out.Status == "queued"
	if pending {
		out.Status = "running"
	}
	if !json.Valid(out.Result) {
		out.Result = []byte("null")
	}
	_, err = db.Exec(ctx, `UPDATE ai_runs SET status=$2,output=$3::jsonb,upstream_request_id=$4,updated_at=now() WHERE id=$1::uuid AND status IN ('submitting','running')`, runID, out.Status, out.Result, upstream)
	return pending, err
}
