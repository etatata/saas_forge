package platformruntime

import (
	"context"
	"database/sql"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"saasforge.local/backend/internal/ai/provider"
	"saasforge.local/backend/internal/queue"
	"saasforge.local/backend/internal/testutil"
)

type asyncPredictionFixture struct {
	provider.Adapter
	submits   int
	queries   []string
	models    []string
	submitErr error
}

func (f *asyncPredictionFixture) Submit(_ context.Context, input provider.Input) (provider.Output, error) {
	f.submits++
	f.models = append(f.models, input.Model)
	if f.submitErr != nil {
		return provider.Output{}, f.submitErr
	}
	return provider.Output{Provider: "replicate", ProviderRunID: "prediction-001", Status: "queued", Result: []byte(`{"id":"prediction-001","status":"starting"}`)}, nil
}
func (f *asyncPredictionFixture) Query(_ context.Context, id string) (provider.Output, error) {
	f.queries = append(f.queries, id)
	return provider.Output{Provider: "replicate", ProviderRunID: id, Status: "succeeded", Result: []byte(`{"status":"succeeded"}`)}, nil
}

func reopenAIWorkerDB(t *testing.T, db *sql.DB) *pgxpool.Pool {
	t.Helper()
	var schema string
	require.NoError(t, db.QueryRow("SELECT current_schema()").Scan(&schema))
	config, err := pgxpool.ParseConfig(testutil.ReconnectURL(t, db))
	require.NoError(t, err)
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	require.NoError(t, err)
	return pool
}

func seedPrediction(t *testing.T, db *sql.DB) queue.AIJobArgs {
	t.Helper()
	var runID string
	err := db.QueryRow(`WITH
 w AS (INSERT INTO workspaces(name,slug) VALUES('Fixture','worker-fixture') RETURNING id),
 p AS (INSERT INTO ai_providers(key,display_name,enabled) VALUES('replicate','Replicate',true) ON CONFLICT(key) DO UPDATE SET enabled=true RETURNING id),
 c AS (INSERT INTO ai_capabilities(key,media_type) VALUES('fixture-image','image') RETURNING id),
 m AS (INSERT INTO ai_models(provider_id,model_key) SELECT id,'owner/fixture' FROM p RETURNING id),
 r AS (INSERT INTO ai_routes(capability_id,provider_id,model_id) SELECT c.id,p.id,m.id FROM c,p,m RETURNING capability_id,provider_id)
 INSERT INTO ai_runs(workspace_id,capability_id,provider_id,status,input,idempotency_key)
 SELECT w.id,r.capability_id,r.provider_id,'queued','{"prompt":"test"}','worker-fixture' FROM w,r RETURNING id::text`).Scan(&runID)
	require.NoError(t, err)
	return queue.AIJobArgs{RunID: runID}
}

func TestAIWorkerResumesSubmittedPrediction(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	args := seedPrediction(t, db)
	initial := &asyncPredictionFixture{Adapter: provider.Replicate()}
	pool := reopenAIWorkerDB(t, db)
	err := executeAIJob(context.Background(), pool, provider.NewRegistry(initial), args)
	pool.Close()
	require.NoError(t, err)
	require.Equal(t, 1, initial.submits)
	assert.Equal(t, []string{"owner/fixture"}, initial.models)

	// The restarted worker receives only the River run ID and opens a new DB connection.
	resumed := &asyncPredictionFixture{Adapter: provider.Replicate()}
	pool = reopenAIWorkerDB(t, db)
	defer pool.Close()
	require.NoError(t, executeAIJob(context.Background(), pool, provider.NewRegistry(resumed), args))
	assert.Zero(t, resumed.submits)
	assert.Equal(t, []string{"prediction-001"}, resumed.queries)
	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM ai_runs WHERE id=$1", args.RunID).Scan(&status))
	assert.Equal(t, "succeeded", status)
}

type uncertainSubmissionError struct{}

func (uncertainSubmissionError) Error() string {
	return "provider timed out after receiving the submission"
}
func (uncertainSubmissionError) Retryable() bool { return true }

// A response timeout cannot tell us whether the provider accepted a billable submission.
func TestAIWorkerDoesNotResubmitAfterUncertainAcceptance(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	args := seedPrediction(t, db)
	first := &asyncPredictionFixture{Adapter: provider.Replicate(), submitErr: uncertainSubmissionError{}}
	dbPool := reopenAIWorkerDB(t, db)
	_ = executeAIJob(context.Background(), dbPool, provider.NewRegistry(first), args)
	dbPool.Close()
	require.Equal(t, 1, first.submits)

	retry := &asyncPredictionFixture{Adapter: provider.Replicate()}
	dbPool = reopenAIWorkerDB(t, db)
	defer dbPool.Close()
	_ = executeAIJob(context.Background(), dbPool, provider.NewRegistry(retry), args)
	require.Zero(t, retry.submits)
}
