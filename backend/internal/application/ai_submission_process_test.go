package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/testutil"
)

type submissionProcessResult struct {
	AttemptID, RequestKey string
	Permit                bool
}

// A separate process commits the POST permit and is killed before it can record
// a response. The replacement must reuse the original identity without a permit.
func TestSubmissionPermitSurvivesKilledProcess(t *testing.T) {
	f, input := attemptFixture(t)
	var schema string
	if err := f.db.QueryRow(`SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := func(mode string) (*exec.Cmd, string) {
		path := filepath.Join(t.TempDir(), "result.json")
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestSubmissionProcessHelper$", "-test.count=1")
		cmd.Env = append(os.Environ(), "TEST_DATABASE_URL="+testutil.ReconnectURL(t, f.db), "TEST_SUBMISSION_PROCESS_MODE="+mode, "TEST_SUBMISSION_PROCESS_SCHEMA="+schema, "TEST_SUBMISSION_PROCESS_INPUT="+string(raw), "TEST_SUBMISSION_PROCESS_RESULT="+path)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		return cmd, path
	}
	read := func(path string) submissionProcessResult {
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			var result submissionProcessResult
			if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &result) == nil {
				return result
			}
			select {
			case <-ctx.Done():
				t.Fatal("submission helper did not finish its durable transaction")
			case <-tick.C:
			}
		}
	}
	first, path := start("consume")
	before := read(path)
	if !before.Permit || before.AttemptID == "" || before.RequestKey == "" {
		t.Fatal("first process did not acquire stable identity", before)
	}
	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := first.Wait(); err == nil {
		t.Fatal("first process was not killed")
	}
	second, path := start("recover")
	after := read(path)
	if err := second.Wait(); err != nil {
		t.Fatal("replacement process failed", err)
	}
	if after.Permit || after.AttemptID != before.AttemptID || after.RequestKey != before.RequestKey {
		t.Fatal("restart granted a new paid POST", before, after)
	}
	var attempts, submitting, external int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_submission_observations WHERE state='submitting'),(SELECT count(*) FROM ai_attempt_external_ids)`).Scan(&attempts, &submitting, &external); err != nil || attempts != 1 || submitting != 1 || external != 0 {
		t.Fatal("lost response changed durable identities", attempts, submitting, external, err)
	}
}

func TestSubmissionProcessHelper(t *testing.T) {
	mode := os.Getenv("TEST_SUBMISSION_PROCESS_MODE")
	if mode == "" {
		return
	}
	schema := os.Getenv("TEST_SUBMISSION_PROCESS_SCHEMA")
	if !regexp.MustCompile(`^test_[0-9a-f]{24}$`).MatchString(schema) || (mode != "consume" && mode != "recover") {
		t.Fatal("invalid isolated process scope")
	}
	var input ai.AttemptInput
	if json.Unmarshal([]byte(os.Getenv("TEST_SUBMISSION_PROCESS_INPUT")), &input) != nil {
		t.Fatal("invalid synthetic attempt")
	}
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	store := aistore.New(tx)
	attempt, err := ai.PrepareAttemptTx(ctx, store, input, time.Now())
	if err != nil {
		t.Fatal("prepare original identity", err)
	}
	permit, err := ai.BeginSubmissionTx(ctx, store, input.WorkspaceID, attempt.ID, time.Now())
	if err != nil {
		t.Fatal("check durable POST permit", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal("commit POST permit", err)
	}
	raw, err := json.Marshal(submissionProcessResult{AttemptID: attempt.ID, RequestKey: attempt.ProviderRequestKey, Permit: permit})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("TEST_SUBMISSION_PROCESS_RESULT"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if mode == "consume" {
		time.Sleep(time.Minute)
	}
}
