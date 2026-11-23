package application

import (
	"bytes"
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
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/migrations"
)

func aiCaptureConfig() ai.CaptureConfig {
	return ai.CaptureConfig{Key: bytes.Repeat([]byte{8}, 32), KeyID: "synthetic-capture-v1", MaxBytes: 65536, RetainBytes: 65536, SegmentBytes: 32, FailureTimeout: time.Second}
}

// This exercises the committed transport boundary, not just an in-memory sink.
func TestAICapturePersistsEncryptedSegmentsBeforeSendingAndStopsOnStoreFailure(t *testing.T) {
	f, in := attemptFixture(t)
	attempt, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	capture, err := NewAIEvidenceCapture(f.transactions, f.session, f.wid, attempt.ID, f.now, aiCaptureConfig())
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	adapter, err := ai.NewBailianAdapter(ai.BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "PRIVATE_KEY", Model: in.Selection.Model, Capture: capture, CaptureTimeout: time.Second, HTTPClient: &http.Client{Transport: evidenceTransport(func(*http.Request) (*http.Response, error) {
		requests++
		var count int
		if err := f.db.QueryRow(`SELECT count(*) FROM ai_evidence_captures WHERE state='complete'`).Scan(&count); err != nil || count != 1 {
			t.Fatal("transport before durable capture", err)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"output":{"task_id":"synthetic-task","task_status":"PENDING"},"secret":"PRIVATE_RESPONSE"}`))}, nil
	})}})
	if err != nil {
		t.Fatal(err)
	}
	input := ai.SubmitRequest{Prompt: "PRIVATE_PROMPT", MediaURL: "https://example.test/?signature=PRIVATE_SIGNATURE", Duration: 3, Resolution: "720P"}
	if _, err := adapter.Submit(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	var saved string
	if err := f.db.QueryRow(`SELECT jsonb_build_object('e',(SELECT jsonb_agg(to_jsonb(e)) FROM ai_attempt_evidence e),'c',(SELECT jsonb_agg(to_jsonb(c)) FROM ai_evidence_captures c),'o',(SELECT jsonb_agg(to_jsonb(o)) FROM ai_evidence_objects o))::text`).Scan(&saved); err != nil || strings.Contains(saved, "PRIVATE_") || strings.Contains(saved, "https://") {
		t.Fatal("secret or raw URL persisted", err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION fail_ai_object() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'PRIVATE_STORAGE_EXCEPTION'; END $$; CREATE TRIGGER fail_ai_object BEFORE INSERT ON ai_evidence_objects FOR EACH ROW EXECUTE FUNCTION fail_ai_object()`); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Submit(context.Background(), input); !errors.Is(err, ai.ErrEvidenceUnavailable) || requests != 1 {
		t.Fatal("capture fault sent a second request", err)
	}
	var failures, objects, observations int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_evidence_captures WHERE state='capture_failed' AND reason='PERSISTENCE_FAILED'),(SELECT count(*) FROM ai_evidence_objects),(SELECT count(*) FROM ai_attempt_evidence)`).Scan(&failures, &objects, &observations); err != nil || failures != 1 || objects < 2 || observations != 3 {
		t.Fatal("failed object transaction did not preserve safe failure", failures, objects, observations, err)
	}
	for _, q := range []string{`UPDATE ai_evidence_captures SET reason=''`, `DELETE FROM ai_evidence_objects`, `TRUNCATE ai_evidence_captures CASCADE`} {
		if _, err := f.db.Exec(q); err == nil {
			t.Fatal("immutable capture changed")
		}
	}
}

func TestAICaptureObjectFailureRollsBackWholeTransaction(t *testing.T) {
	f, in := attemptFixture(t)
	attempt, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION fail_ai_object() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'PRIVATE_STORAGE_EXCEPTION'; END $$; CREATE TRIGGER fail_ai_object BEFORE INSERT ON ai_evidence_objects FOR EACH ROW EXECUTE FUNCTION fail_ai_object()`); err != nil {
		t.Fatal(err)
	}
	event := ai.EvidenceInput{WorkspaceID: f.wid, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: ai.EvidencePoll, ObservedAt: f.now()}
	cfg := aiCaptureConfig()
	calls := 0
	cfg.Persist = func(ctx context.Context, input ai.EvidenceInput, r ai.CaptureRecord) error {
		calls++
		if calls > 1 {
			return ai.ErrEvidenceUnavailable
		} // simulate total store outage on the safe fallback
		return f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error { return ai.RecordCaptureTx(ctx, aistore.New(tx), input, r) })
	}
	collector, err := ai.NewEvidenceCollector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := collector.Capture(context.Background(), event); !errors.Is(err, ai.ErrEvidenceUnavailable) {
		t.Fatal(err)
	}
	var evidence, captures, objects int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempt_evidence),(SELECT count(*) FROM ai_evidence_captures),(SELECT count(*) FROM ai_evidence_objects)`).Scan(&evidence, &captures, &objects); err != nil || evidence != 0 || captures != 0 || objects != 0 {
		t.Fatal("partial encrypted evidence committed", evidence, captures, objects, err)
	}
}

func TestAICaptureMigrationPreservesOldEvidenceWithoutInventingObjects(t *testing.T) {
	source := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "0069_" {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		source[entry.Name()] = &fstest.MapFile{Data: data}
	}
	f, input := attemptFixture(t, source)
	attempt, err := prepareHistoricalAttempt(f, input)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	event := ai.EvidenceInput{WorkspaceID: f.wid, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: ai.EvidencePoll, ObservedAt: f.now()}
	var original ai.Evidence
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		original, err = ai.RecordEvidenceTx(ctx, historicalAI(tx), event)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := database.Migrate(ctx, f.db, migrations.Files); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		again, err := ai.RecordEvidenceTx(ctx, aistore.New(tx), event)
		if err != nil || again != original {
			t.Fatal("migration rewrote historical evidence", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM ai_evidence_captures`).Scan(&count); err != nil || count != 0 {
		t.Fatal("migration invented encrypted capture", count, err)
	}
	cutoff := jobTimingClock(t, f)
	facts := readNativeProviderTiming(t, f, attempt.RunID, cutoff)
	if _, complete := ai.ReconstructProviderWait(facts, cutoff); len(facts) != 1 || complete {
		t.Fatal("migration invented measured waiting for an older observation", facts)
	}
}

func TestAICaptureDatabaseRejectsMissingSegmentsAndMismatchedEvidence(t *testing.T) {
	f, input := attemptFixture(t)
	attempt, err := prepareAttempt(f, input)
	if err != nil {
		t.Fatal(err)
	}
	event := ai.EvidenceInput{WorkspaceID: f.wid, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: ai.EvidencePoll, ObservedAt: f.now()}
	ctx := context.Background()
	var evidence ai.Evidence
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		evidence, err = ai.RecordEvidenceTx(ctx, aistore.New(tx), event)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Direct SQL must not bypass transaction-final object completeness or digest association.
	for _, badDigest := range []bool{false, true} {
		tx, err := f.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		id := kernel.NewID()
		digest := evidence.Digest
		if badDigest {
			digest = strings.Repeat("0", 64)
		}
		_, err = tx.Exec(`INSERT INTO ai_evidence_captures(id,workspace_id,attempt_id,evidence_id,state,reason,key_id,original_bytes,stored_bytes,digest,segment_count) VALUES($1,$2,$3,$4,'complete','','synthetic-key',$5,$5,$6,1)`, id, f.wid, attempt.ID, evidence.ID, evidence.MetadataBytes, digest)
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if badDigest {
			_, err = tx.Exec(`INSERT INTO ai_evidence_objects(capture_id,number,plain_bytes,nonce,ciphertext) VALUES($1,1,$2,$3,$4)`, id, evidence.MetadataBytes, make([]byte, 12), make([]byte, evidence.MetadataBytes+16))
			if err != nil {
				tx.Rollback()
				t.Fatal(err)
			}
		}
		if err := tx.Commit(); err == nil {
			t.Fatal("incomplete or unrelated object committed")
		}
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM ai_evidence_captures`).Scan(&count); err != nil || count != 0 {
		t.Fatal("invalid objects remained", err)
	}
}
