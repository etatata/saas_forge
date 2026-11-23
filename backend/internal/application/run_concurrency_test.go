package application

import (
	"context"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
	"time"
)

func confirmWithCompetingMembers(t *testing.T, f admissionFixture, first, alternative QuoteRequest) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	uid := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'run-concurrent@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, uid, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'admin')`, f.wid, uid); err != nil {
		t.Fatal(err)
	}
	other, _, err := f.auth.Login(ctx, identity.Merchant, "run-concurrent@example.test", "input-admission-fixture-only", "", "run-concurrent")
	if err != nil {
		t.Fatal(err)
	}
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := blocker.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7162050)`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION hold_run_insert() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(7162050); RETURN NEW; END $$; CREATE TRIGGER hold_run_insert BEFORE INSERT ON workflow_runs FOR EACH ROW EXECUTE FUNCTION hold_run_insert()`); err != nil {
		t.Fatal(err)
	}
	defer f.db.Exec(`DROP FUNCTION hold_run_insert() CASCADE`)
	waitFor := func(count int) {
		t.Helper()
		for {
			var waiting int
			if err := f.db.QueryRowContext(ctx, `WITH RECURSIVE waiting AS (SELECT pid FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)) UNION SELECT a.pid FROM pg_stat_activity a JOIN waiting w ON w.pid=ANY(pg_blocking_pids(a.pid))) SELECT count(*) FROM waiting`, pid).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting >= count {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	original, competing := make(chan error, 1), make(chan error, 1)
	go func() {
		original <- f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, first.ID, "confirm")
	}()
	waitFor(1)
	go func() {
		competing <- f.service.ConfirmQuoteAndSubmit(ctx, other, f.wid, f.project, alternative.ID, "concurrent-alternative")
	}()
	waitFor(2)
	if err := blocker.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := <-original; err != nil {
		t.Fatal("first confirmation failed", err)
	}
	if err := <-competing; !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("concurrent alternative quote consumed: %v", err)
	}
	results := make(chan error, 2)
	for i, session := range []identity.Session{f.session, other} {
		key := []string{"same-quote-a", "same-quote-b"}[i]
		go func(s identity.Session, key string) {
			results <- f.service.ConfirmQuoteAndSubmit(ctx, s, f.wid, f.project, first.ID, key)
		}(session, key)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal("same quote lost concurrent recovery", err)
		}
	}
}
