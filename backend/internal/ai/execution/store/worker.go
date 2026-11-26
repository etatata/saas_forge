// Package store contains AI execution persistence adapters.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"saasforge.local/backend/internal/ai/provider"
)

type Querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func ExecuteJob(ctx context.Context, db Querier, registry *provider.Registry, runID string) error {
	if db == nil || registry == nil || runID == "" {
		return errors.New("AI execution handler is unavailable")
	}
	var providerKey, status string
	var payload []byte
	if err := db.QueryRow(ctx, `
		SELECT p.key, r.input, r.status
		FROM ai_runs r
		JOIN ai_providers p ON p.id = r.provider_id
		WHERE r.id = $1::uuid
		FOR UPDATE`, runID).Scan(&providerKey, &payload, &status); err != nil {
		return err
	}
	if status != "queued" && status != "running" {
		return nil
	}
	adapter, ok := registry.Resolve(providerKey)
	if !ok {
		return fmt.Errorf("AI provider is unavailable: %s", providerKey)
	}
	output, err := adapter.Submit(ctx, provider.Input{Payload: payload})
	if err != nil {
		if adapter.ClassifyError(err) == provider.ErrorRetryable {
			_, _ = db.Exec(ctx, `UPDATE ai_runs SET status = 'queued', updated_at = now() WHERE id = $1::uuid`, runID)
			return err
		}
		_, updateErr := db.Exec(ctx, `UPDATE ai_runs SET status = 'failed', error_code = $2, updated_at = now() WHERE id = $1::uuid`, runID, "provider_error")
		return errors.Join(err, updateErr)
	}
	result := output.Result
	if len(result) == 0 {
		result = []byte(`{}`)
	} else if !json.Valid(result) {
		encoded, marshalErr := json.Marshal(map[string]string{"raw": string(result)})
		if marshalErr != nil {
			return marshalErr
		}
		result = encoded
	}
	_, err = db.Exec(ctx, `
		UPDATE ai_runs
		SET status = $2, output = $3::jsonb, updated_at = now()
		WHERE id = $1::uuid`, runID, output.Status, result)
	return err
}
