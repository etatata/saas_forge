package application

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"dianying.local/backend/internal/ai"
	aireadmodel "dianying.local/backend/internal/ai/readmodel"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/migrations"
)

func TestAIEvidencePersistsDirectionsReplayAndImmutableHistory(t *testing.T) {
	fixture, input := attemptFixture(t)
	attempt, err := prepareAttempt(fixture, input)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	record := func(input ai.EvidenceInput) (ai.Evidence, error) {
		var output ai.Evidence
		err := fixture.transactions.WithWorkspaceTx(ctx, fixture.session, fixture.wid, func(tx *sql.Tx) error {
			var err error
			output, err = ai.RecordEvidenceTx(ctx, aistore.New(tx), input)
			return err
		})
		return output, err
	}
	event := ai.EvidenceInput{WorkspaceID: fixture.wid, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: ai.EvidenceRequest, ObservedAt: fixture.now(),
		Metadata: ai.EvidenceMetadata{Model: input.Selection.Model, Duration: 2, Resolution: "720P", Watermark: true}}
	first, err := record(event)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := record(event); err != nil || again != first {
		t.Fatal("persistent replay changed original fact", err)
	}
	event.Metadata.Duration = 3
	if _, err := record(event); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("event was overwritten", err)
	}
	for _, direction := range []ai.EvidenceDirection{ai.EvidenceResponse, ai.EvidencePoll, ai.EvidencePoll, ai.EvidenceCallback, ai.EvidenceRetrieval, ai.EvidenceResult} {
		event.EventID, event.Direction = kernel.NewID(), direction
		event.Metadata = ai.EvidenceMetadata{HTTPStatus: 200, ProviderState: "SUCCEEDED"}
		if _, err := record(event); err != nil {
			t.Fatal("response did not append", err)
		}
	}
	var count, maximum int
	if err := fixture.db.QueryRow(`SELECT count(*),max(sequence) FROM ai_attempt_evidence`).Scan(&count, &maximum); err != nil || count != 7 || maximum != 7 {
		t.Fatal("evidence was not ordered and append only", count, maximum, err)
	}
	if err := fixture.transactions.WithWorkspaceTx(ctx, fixture.session, fixture.wid, func(tx *sql.Tx) error {
		reader := aireadmodel.EvidenceQueries(tx)
		items, err := reader.AttemptEvidence(ctx, fixture.wid, attempt.ID, 1, 2)
		if err != nil || len(items) != 2 || items[0].Sequence != 2 || items[1].Sequence != 3 || items[0].PayloadState != "no_body" {
			t.Fatal("read model lost ordered safe observations", err)
		}
		items, err = reader.AttemptEvidence(ctx, kernel.NewID(), attempt.ID, 0, 20)
		if err != nil || len(items) != 0 {
			t.Fatal("read model crossed workspace", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{`UPDATE ai_attempt_evidence SET payload_state='no_body'`, `DELETE FROM ai_attempt_evidence`, `TRUNCATE ai_attempt_evidence`} {
		if _, err := fixture.db.Exec(query); err == nil {
			t.Fatal("immutable evidence changed", query)
		}
	}
	event.WorkspaceID = kernel.NewID()
	if _, err := record(event); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("cross-space evidence attached", err)
	}
}

func TestAIEvidenceConcurrentReplayAndAppendUseAttemptLock(t *testing.T) {
	for _, replay := range []bool{true, false} {
		t.Run(map[bool]string{true: "replay", false: "append"}[replay], func(t *testing.T) {
			fixture, input := attemptFixture(t)
			attempt, err := prepareAttempt(fixture, input)
			if err != nil {
				t.Fatal(err)
			}
			ctx, first, second, firstPID, secondPID := attemptTransactionPair(t, fixture)
			event := ai.EvidenceInput{WorkspaceID: fixture.wid, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: ai.EvidencePoll, ObservedAt: fixture.now()}
			original, err := ai.RecordEvidenceTx(ctx, aistore.New(first), event)
			if err != nil {
				t.Fatal(err)
			}
			if !replay {
				event.EventID = kernel.NewID()
			}
			type result struct {
				evidence ai.Evidence
				err      error
			}
			done := make(chan result, 1)
			go func() {
				evidence, err := ai.RecordEvidenceTx(ctx, aistore.New(second), event)
				if err == nil {
					err = second.Commit()
				}
				done <- result{evidence, err}
			}()
			waitAttemptTransactionLock(t, ctx, fixture, firstPID, secondPID, false)
			if err := first.Commit(); err != nil {
				t.Fatal(err)
			}
			out := <-done
			if out.err != nil || (replay && out.evidence != original) || (!replay && out.evidence.Sequence != 2) {
				t.Fatal("competing event lost order or duplicated original", out.evidence, out.err)
			}
		})
	}
}

func TestAIEvidenceMigrationPreservesAttemptAndDoesNotInventEvidence(t *testing.T) {
	source := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "0068_" {
			continue
		}
		body, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		source[entry.Name()] = &fstest.MapFile{Data: body}
	}
	fixture, input := attemptFixture(t, source)
	original, err := prepareHistoricalAttempt(fixture, input)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(context.Background(), fixture.db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if again, err := prepareAttempt(fixture, input); err != nil || again != original {
		t.Fatal("migration changed historical attempt", err)
	}
	var count int
	if err := fixture.db.QueryRow(`SELECT count(*) FROM ai_attempt_evidence`).Scan(&count); err != nil || count != 0 {
		t.Fatal("migration invented provider evidence", count, err)
	}
	if err := database.Migrate(context.Background(), fixture.db, migrations.Files); err != nil {
		t.Fatal("migration replay", err)
	}
}

type evidenceTransport func(*http.Request) (*http.Response, error)

func (transport evidenceTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestAIEvidenceAdapterCommitsSafeActualRequestBeforeTransport(t *testing.T) {
	fixture, input := attemptFixture(t)
	attempt, err := prepareAttempt(fixture, input)
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	canceledTransport := false
	callContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	adapter, err := ai.NewBailianAdapter(ai.BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "SYNTHETIC_PRIVATE_KEY", Model: input.Selection.Model,
		CaptureTimeout: time.Second, Capture: func(ctx context.Context, direction ai.EvidenceDirection, metadata ai.EvidenceMetadata) error {
			return fixture.transactions.WithWorkspaceTx(ctx, fixture.session, fixture.wid, func(tx *sql.Tx) error {
				_, err := ai.RecordEvidenceTx(ctx, aistore.New(tx), ai.EvidenceInput{WorkspaceID: fixture.wid, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: direction, Metadata: metadata, ObservedAt: fixture.now()})
				return err
			})
		}, HTTPClient: &http.Client{Transport: evidenceTransport(func(request *http.Request) (*http.Response, error) {
			requests++
			if canceledTransport {
				cancel()
				return nil, context.Canceled
			}
			var count int
			if err := fixture.db.QueryRow(`SELECT count(*) FROM ai_attempt_evidence WHERE direction='request' AND duration=3 AND watermark=true`).Scan(&count); err != nil || count != 1 {
				t.Fatal("transport preceded committed actual-parameter capture", count, err)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"synthetic-task-1","task_status":"PENDING"},"request_id":"synthetic-request-1","secret":"SYNTHETIC_PRIVATE_RESPONSE"}`))}, nil
		})}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Submit(context.Background(), ai.SubmitRequest{Prompt: "SYNTHETIC_PRIVATE_PROMPT", MediaURL: "https://example.test/?signature=SYNTHETIC_PRIVATE_SIGNATURE", Duration: 3, Resolution: "720P"}); err != nil {
		t.Fatal(err)
	}
	var saved string
	if err := fixture.db.QueryRow(`SELECT jsonb_agg(to_jsonb(e))::text FROM ai_attempt_evidence e`).Scan(&saved); err != nil || strings.Contains(saved, "SYNTHETIC_PRIVATE") || strings.Contains(saved, "https://") || requests != 1 {
		t.Fatal("private body entered persistent evidence", err)
	}
	canceledTransport = true
	if _, err := adapter.Query(callContext, "synthetic-task-1"); !errors.Is(err, ai.ErrUnavailable) {
		t.Fatal("canceled network result did not retain its safe failure", err)
	}
	var failures int
	if err := fixture.db.QueryRow(`SELECT count(*) FROM ai_attempt_evidence WHERE direction='poll' AND transport_state='transport_failed' AND http_status=0`).Scan(&failures); err != nil || failures != 1 || requests != 2 {
		t.Fatal("caller cancellation lost persistent failure observation", failures, err)
	}
}

func TestAIEvidenceFailureRollsBackAttemptAndEvidence(t *testing.T) {
	fixture, input := attemptFixture(t)
	if _, err := fixture.db.Exec(`CREATE FUNCTION evidence_write_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_EVIDENCE_FAILURE'; END $$; CREATE TRIGGER evidence_write_failure BEFORE INSERT ON ai_attempt_evidence FOR EACH ROW EXECUTE FUNCTION evidence_write_failure()`); err != nil {
		t.Fatal(err)
	}
	err := fixture.transactions.WithWorkspaceTx(context.Background(), fixture.session, fixture.wid, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		attempt, err := ai.PrepareAttemptTx(context.Background(), store, input, fixture.now())
		if err != nil {
			return err
		}
		_, err = ai.RecordEvidenceTx(context.Background(), store, ai.EvidenceInput{WorkspaceID: fixture.wid, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: ai.EvidencePoll, ObservedAt: fixture.now()})
		return err
	})
	if err == nil {
		t.Fatal("write fault disappeared")
	}
	var attempts, evidence int
	if err := fixture.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_attempt_evidence)`).Scan(&attempts, &evidence); err != nil || attempts != 0 || evidence != 0 {
		t.Fatal("failed evidence partially committed", attempts, evidence, err)
	}
}
