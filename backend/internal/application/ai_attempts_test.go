package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"github.com/jackc/pgx/v5/pgconn"
)

func attemptFixture(t *testing.T, sources ...fs.FS) (admissionFixture, ai.AttemptInput) {
	t.Helper()
	f, req, _, _ := confirmationFixture(t, sources...)
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "attempt-grant", 100); err != nil {
		t.Fatal(err)
	}
	confirm := func() error {
		return f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "attempt-confirm")
	}
	if len(sources) > 0 {
		confirm = func() error { return seedHistoricalConfirmation(ctx, f, req.ID, "attempt-confirm") }
	}
	if err := confirm(); err != nil {
		t.Fatal(err)
	}
	in := ai.AttemptInput{WorkspaceID: f.wid, Number: 1}
	if err := f.db.QueryRow(`SELECT r.id::text,j.id::text,r.billing_unit_id::text FROM workflow_runs r JOIN workflow_jobs j ON j.run_id=r.id`).Scan(&in.RunID, &in.JobID, &in.UnitID); err != nil {
		t.Fatal(err)
	}
	s := &in.Selection
	if err := f.db.QueryRow(`SELECT c.id::text,c.published_version_id::text,c.code,t.id::text,t.published_version_id::text,a.id::text,a.published_version_id::text,r.id::text,r.published_version_id::text,a.provider,a.model,v.account_ref,v.region FROM platform_capabilities c JOIN platform_capability_tiers t ON t.capability_id=c.id JOIN platform_routes r ON r.tier_id=t.id JOIN platform_route_versions v ON v.id=r.published_version_id JOIN platform_model_tier_assignments a ON a.id=v.assignment_id WHERE c.code='video.image_to_video'`).Scan(&s.CapabilityID, &s.CapabilityVersionID, &s.CapabilityCode, &s.TierID, &s.TierVersionID, &s.AssignmentID, &s.AssignmentVersionID, &s.RouteID, &s.RouteVersionID, &s.Provider, &s.Model, &s.AccountRef, &s.Region); err != nil {
		t.Fatal(err)
	}
	return f, in
}
func prepareAttempt(f admissionFixture, in ai.AttemptInput) (ai.Attempt, error) {
	var a ai.Attempt
	err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		a, err = ai.PrepareAttemptTx(context.Background(), aistore.New(tx), in, f.now())
		return err
	})
	if err != nil {
		return ai.Attempt{}, err
	}
	return a, nil
}

// These transactions deliberately bypass the fixture's merchant transaction
// locks: authorization is fixed by the fixture, and this test must reach the AI
// port's own contention, not serialize on account/workspace rows first.
func attemptTransactionPair(t *testing.T, f admissionFixture) (context.Context, *sql.Tx, *sql.Tx, int, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	first, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	second, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		first.Rollback()
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); first.Rollback(); second.Rollback() })
	var firstPID, secondPID int
	if err := first.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&firstPID); err != nil {
		t.Fatal(err)
	}
	if err := second.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&secondPID); err != nil {
		t.Fatal(err)
	}
	return ctx, first, second, firstPID, secondPID
}
func waitAttemptTransactionLock(t *testing.T, ctx context.Context, f admissionFixture, blocker, waiting int, advisory bool) {
	t.Helper()
	for {
		var found bool
		var event string
		if err := f.db.QueryRowContext(ctx, `SELECT COALESCE(bool_or($1=ANY(pg_blocking_pids(pid))),false),COALESCE(max(wait_event),'') FROM pg_stat_activity WHERE pid=$2 AND wait_event_type='Lock'`, blocker, waiting).Scan(&found, &event); err != nil {
			t.Fatal(err)
		}
		if found {
			if advisory && event != "advisory" {
				t.Fatalf("preparation did not wait on its advisory slot: %s", event)
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("attempt transaction never reached its own lock", ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
}
func TestAttemptPortsKeepOneIdentityUnderConcurrencyAndPreserveHistoricalRoute(t *testing.T) {
	f, in := attemptFixture(t)
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM ai_attempts`).Scan(&count); err != nil || count != 0 {
		t.Fatal("admission/confirmation invented provider calls", count, err)
	}
	ctx, first, second, firstPID, secondPID := attemptTransactionPair(t, f)
	a, err := ai.PrepareAttemptTx(ctx, aistore.New(first), in, f.now())
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		attempt ai.Attempt
		err     error
	}
	done := make(chan result, 1)
	go func() {
		b, err := ai.PrepareAttemptTx(ctx, aistore.New(second), in, f.now())
		if err == nil {
			err = second.Commit()
		}
		done <- result{b, err}
	}()
	waitAttemptTransactionLock(t, ctx, f, firstPID, secondPID, true)
	if err := first.Commit(); err != nil {
		t.Fatal(err)
	}
	r := <-done
	b := r.attempt
	if r.err != nil {
		t.Fatal(r.err)
	}
	if a.ID == "" || a != b {
		t.Fatal("competing preparation changed attempt/request identity", a, b)
	}
	if _, err := f.db.Exec(`UPDATE platform_routes SET status='disabled' WHERE id=$1`, in.Selection.RouteID); err != nil {
		t.Fatal(err)
	}
	replay, err := prepareAttempt(f, in)
	if err != nil || replay != a {
		t.Fatal("historical identity lost after catalog lifecycle change", err)
	}
	for _, query := range []string{`UPDATE ai_attempts SET provider_request_key='11111111-1111-1111-1111-111111111111'`, `DELETE FROM ai_attempts`, `TRUNCATE ai_attempts CASCADE`} {
		if _, err := f.db.Exec(query); err == nil {
			t.Fatal("attempt history mutated", query)
		}
	}
}

func TestAttemptExternalIdentityConcurrencyUsesItsOwnLocks(t *testing.T) {
	for _, scenario := range []string{"same_attempt_replay", "different_attempt_same_provider_id"} {
		t.Run(scenario, func(t *testing.T) {
			f, in := attemptFixture(t)
			a, err := prepareAttempt(f, in)
			if err != nil {
				t.Fatal(err)
			}
			target := a
			if scenario == "different_attempt_same_provider_id" {
				in.Number = 2
				target, err = prepareAttempt(f, in)
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, first, second, firstPID, secondPID := attemptTransactionPair(t, f)
			x, err := ai.RecordExternalIdentityTx(ctx, aistore.New(first), f.wid, a.ID, "synthetic-concurrent-task", f.now())
			if err != nil {
				t.Fatal(err)
			}
			type result struct {
				external ai.ExternalIdentity
				err      error
			}
			done := make(chan result, 1)
			go func() {
				y, err := ai.RecordExternalIdentityTx(ctx, aistore.New(second), f.wid, target.ID, x.ExternalID, f.now())
				if err == nil {
					err = second.Commit()
				} else {
					second.Rollback()
				}
				done <- result{y, err}
			}()
			waitAttemptTransactionLock(t, ctx, f, firstPID, secondPID, false)
			if err := first.Commit(); err != nil {
				t.Fatal(err)
			}
			r := <-done
			if scenario == "same_attempt_replay" {
				if r.err != nil || r.external != x {
					t.Fatal("concurrent external replay changed the original identity", r.err)
				}
			} else if !errors.Is(r.err, identity.ErrConflict) {
				t.Fatal("concurrent duplicate provider identity was accepted", r.err)
			}
		})
	}
}
func TestAttemptAssociationsRejectCrossedExecutionAndCatalogFacts(t *testing.T) {
	f, in := attemptFixture(t)
	var task string
	if err := f.db.QueryRow(`SELECT video_task_id::text FROM workflow_runs WHERE id=$1`, in.RunID).Scan(&task); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var next creation.StageIntent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		next, err = f.creation.BeginNextConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: task, Stage: "production", Key: "next-attempt-stage"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	q := QuoteRequest{ID: "second-attempt-quote", WorkspaceID: f.wid, ProjectRef: f.project, ConfirmationID: next.ConfirmationID, TierID: in.Selection.TierID, Quantity: "1"}
	if _, err := f.service.CreateQuote(ctx, f.session, q); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, q.ID, "second-attempt-confirm"); err != nil {
		t.Fatal(err)
	}
	var otherJob, otherUnit string
	if err := f.db.QueryRow(`SELECT j.id::text,r.billing_unit_id::text FROM workflow_runs r JOIN workflow_jobs j ON j.run_id=r.id WHERE r.confirmation_id=$1`, next.ConfirmationID).Scan(&otherJob, &otherUnit); err != nil {
		t.Fatal(err)
	}
	draftVersion := identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO platform_capability_versions(id,capability_id,version,state,name,spec,created_by,created_at) SELECT $1,capability_id,version+100,'draft',name,spec,created_by,created_at FROM platform_capability_versions WHERE id=$2`, draftVersion, in.Selection.CapabilityVersionID); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*ai.AttemptInput){
		"space":                    func(x *ai.AttemptInput) { x.WorkspaceID = identity.NewID() },
		"job_from_other_run":       func(x *ai.AttemptInput) { x.JobID = otherJob },
		"unit_from_other_run":      func(x *ai.AttemptInput) { x.UnitID = otherUnit },
		"capability_version":       func(x *ai.AttemptInput) { x.Selection.CapabilityVersionID = identity.NewID() },
		"draft_capability_version": func(x *ai.AttemptInput) { x.Selection.CapabilityVersionID = draftVersion },
		"capability_code":          func(x *ai.AttemptInput) { x.Selection.CapabilityCode = "image.generate" },
		"tier_version":             func(x *ai.AttemptInput) { x.Selection.TierVersionID = identity.NewID() },
		"assignment_version":       func(x *ai.AttemptInput) { x.Selection.AssignmentVersionID = identity.NewID() },
		"route_version":            func(x *ai.AttemptInput) { x.Selection.RouteVersionID = identity.NewID() },
		"model":                    func(x *ai.AttemptInput) { x.Selection.Model = "other-synthetic-model" },
		"account":                  func(x *ai.AttemptInput) { x.Selection.AccountRef = "another-account" },
		"region":                   func(x *ai.AttemptInput) { x.Selection.Region = "cn-shanghai" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := in
			change(&bad)
			_, err := prepareAttempt(f, bad)
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "23503" {
				t.Fatalf("crossed identity did not fail its foreign key: %v", err)
			}
		})
	}
	if _, err := prepareAttempt(f, in); err != nil {
		t.Fatal("valid attempt rejected after rolled-back identity errors", err)
	}
}
func TestAttemptExternalIDsCannotRetargetOrDuplicateProviderRequest(t *testing.T) {
	f, in := attemptFixture(t)
	a, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	record := func(a ai.Attempt, id string) (ai.ExternalIdentity, error) {
		var out ai.ExternalIdentity
		err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
			var err error
			out, err = ai.RecordExternalIdentityTx(context.Background(), aistore.New(tx), a.WorkspaceID, a.ID, id, f.now())
			return err
		})
		return out, err
	}
	first, err := record(a, "synthetic-provider-task-01")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := record(a, first.ExternalID); err != nil || again != first {
		t.Fatal("external replay changed evidence", err)
	}
	if _, err := record(a, "another-task"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("attempt external identity changed", err)
	}
	in.Number = 2
	second, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := record(second, first.ExternalID); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("same provider task linked to another attempt", err)
	}
	if _, err := f.db.Exec(`UPDATE ai_attempt_external_ids SET external_id='rewritten'`); err == nil {
		t.Fatal("external history mutable")
	}
	if _, err := f.db.Exec(`DELETE FROM ai_attempt_external_ids`); err == nil {
		t.Fatal("external history deleted")
	}
}
func TestAttemptPortFailuresRollBackAllNewIdentityFacts(t *testing.T) {
	f, in := attemptFixture(t)
	for i, table := range []string{"ai_attempts", "ai_attempt_external_ids"} {
		t.Run(table, func(t *testing.T) {
			in.Number = int64(i + 1)
			if _, err := f.db.Exec(fmt.Sprintf(`CREATE FUNCTION attempt_write_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_ATTEMPT_WRITE_FAILURE'; END $$; CREATE TRIGGER attempt_write_failure BEFORE INSERT ON %s FOR EACH ROW EXECUTE FUNCTION attempt_write_failure()`, table)); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := f.db.Exec(`DROP FUNCTION attempt_write_failure() CASCADE`); err != nil {
					t.Error(err)
				}
			})
			err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
				store := aistore.New(tx)
				a, err := ai.PrepareAttemptTx(context.Background(), store, in, f.now())
				if err != nil {
					return err
				}
				_, err = ai.RecordExternalIdentityTx(context.Background(), store, f.wid, a.ID, "synthetic-failed-task", f.now().Add(time.Second))
				return err
			})
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "SYNTHETIC_ATTEMPT_WRITE_FAILURE" {
				t.Fatal("failure was not propagated", err)
			}
			var attempts, external int
			if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_attempt_external_ids)`).Scan(&attempts, &external); err != nil || attempts != 0 || external != 0 {
				t.Fatal("attempt writes partially committed", attempts, external, err)
			}
		})
	}
}
