package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"github.com/jackc/pgx/v5/pgconn"
)

func confirmationWaitLicense(t *testing.T, f *admissionFixture) *atomic.Int64 {
	t.Helper()
	ctx := context.Background()
	clock := &atomic.Int64{}
	clock.Store(f.now().Unix())
	now := func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	f.service.now = now
	f.service.creation = f.creationAt(t, now)
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	// Only license metadata is exercised. Neither byte store nor decoder is called.
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.service.creation), objects, filevault.DockerValidator{Image: "synthetic-unused-validator"}, now)
	_, version := workMetadataFileFixture(t, *f)
	_, err = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: version, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now().Add(time.Minute).Format(time.RFC3339), EvidenceRef: "synthetic:confirmation-wait"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.AddProjectLicenseRequirement(ctx, f.session, f.wid, f.project, assets.LicenseRequirement{SubjectType: "file", SubjectID: version, Purpose: "marketing", Region: "CN"}); err != nil {
		t.Fatal(err)
	}
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, "0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, "0"); err != nil {
		t.Fatal(err)
	}
	return clock
}
func confirmationMoneySnapshot(t *testing.T, f admissionFixture) string {
	t.Helper()
	var state map[string]json.RawMessage
	if err := json.Unmarshal([]byte(marketingStateSnapshot(t, f.db)), &state); err != nil {
		t.Fatal(err)
	}
	// A known denial may append its independent rejection after the rollback.
	delete(state, "creation_task_events")
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
func holdConfirmationWallet(t *testing.T, ctx context.Context, f admissionFixture, project ...bool) (func(), func(context.Context, int)) {
	t.Helper()
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	var pid int
	if err := tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	query := `SELECT id FROM billing_wallets WHERE workspace_id=$1 FOR UPDATE`
	arg := f.wid
	if len(project) > 0 && project[0] {
		query = `SELECT id FROM projects WHERE id=$1 FOR UPDATE`
		arg = f.project
	}
	if _, err := tx.ExecContext(ctx, query, arg); err != nil {
		t.Fatal(err)
	}
	return func() {
			if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
				t.Fatal(err)
			}
		}, func(ctx context.Context, n int) {
			for {
				var waiting int
				if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))`, pid).Scan(&waiting); err != nil {
					t.Fatal(err)
				}
				if waiting >= n {
					return
				}
				if ctx.Err() != nil {
					t.Fatal(ctx.Err())
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
}
func TestConfirmationRevalidatesLicenseAndSessionAfterWalletAndQueueWait(t *testing.T) {
	for _, point := range []string{"wallet", "queue"} {
		for _, cause := range []string{"license_expires", "session_revoked"} {
			t.Run(point+"/"+cause, func(t *testing.T) {
				f, req, _, _ := confirmationFixture(t)
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				clock := confirmationWaitLicense(t, &f)
				session, token, err := f.auth.Login(ctx, identity.Merchant, f.session.Email, "input-admission-fixture-only", "", "confirmation-guard")
				if err != nil {
					t.Fatal(err)
				}
				f.session = session
				if err := f.service.billing.Grant(ctx, f.session, f.wid, "wait-guard-grant", 100); err != nil {
					t.Fatal(err)
				}
				before := confirmationMoneySnapshot(t, f)
				var release func()
				var wait func(context.Context, int)
				if point == "wallet" {
					release, wait = holdConfirmationWallet(t, ctx, f)
				} else {
					release, wait = pauseVariantInsert(t, f, "workflow_runs", "true")
				}
				done := make(chan error, 1)
				go func() {
					done <- f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "guarded-confirmation")
				}()
				wait(ctx, 1)
				if cause == "license_expires" {
					clock.Add(60)
				} else {
					if err := f.auth.Logout(ctx, identity.Merchant, token); err != nil {
						t.Fatal(err)
					}
				}
				release()
				err = <-done
				if cause == "license_expires" {
					var blocked *assets.LicenseBlockedError
					if !errors.As(err, &blocked) {
						t.Fatal("confirmation admitted a license expired during its wait", err)
					}
				} else if !errors.Is(err, identity.ErrUnauthenticated) {
					t.Fatal("confirmation admitted a session logged out during its wait", err)
				}
				if after := confirmationMoneySnapshot(t, f); after != before {
					t.Fatal("late gate rejection retained money, task, execution or receipt changes")
				}
				var queued, rejected int
				if err := f.db.QueryRow(`SELECT count(*) FILTER(WHERE kind='stage_queued'),count(*) FILTER(WHERE kind='confirmation_rejected' AND reason_code='LICENSE_BLOCKED') FROM creation_task_events`).Scan(&queued, &rejected); err != nil {
					t.Fatal(err)
				}
				want := 0
				if cause == "license_expires" {
					want = 1
				}
				if queued != 0 || rejected != want {
					t.Fatal("late rejection fabricated queued event or lost denial", queued, rejected)
				}
			})
		}
	}
}

func TestConfirmationReceiptRevalidatesSessionAfterProjectWait(t *testing.T) {
	f, req, _, _ := confirmationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	session, token, err := f.auth.Login(ctx, identity.Merchant, f.session.Email, "input-admission-fixture-only", "", "receipt-wait")
	if err != nil {
		t.Fatal(err)
	}
	f.session = session
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "receipt-wait-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "original-confirmation"); err != nil {
		t.Fatal(err)
	}
	before := confirmationMoneySnapshot(t, f)
	release, wait := holdConfirmationWallet(t, ctx, f, true)
	done := make(chan error, 1)
	go func() {
		done <- f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "original-confirmation")
	}()
	wait(ctx, 1)
	if err := f.auth.Logout(ctx, identity.Merchant, token); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-done; !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatal("revoked session recovered a receipt after waiting", err)
	}
	if confirmationMoneySnapshot(t, f) != before {
		t.Fatal("denied receipt replay changed committed financial/execution facts")
	}
}

func TestConfirmationCommitFailureRollsBackEveryFactAndAllowsOriginalActionRetry(t *testing.T) {
	f, req, _, _ := confirmationFixture(t)
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "commit-guard-grant", 100); err != nil {
		t.Fatal(err)
	}
	before := marketingStateSnapshot(t, f.db)
	if _, err := f.db.Exec(`CREATE FUNCTION reject_confirmation_commit() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'SYNTHETIC_CONFIRMATION_COMMIT';END$$;CREATE CONSTRAINT TRIGGER reject_confirmation_commit AFTER INSERT ON workflow_submission_receipts DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_confirmation_commit()`); err != nil {
		t.Fatal(err)
	}
	err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "commit-guard-action")
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Message != "SYNTHETIC_CONFIRMATION_COMMIT" {
		t.Fatal("did not reach deferred confirmation failure", err)
	}
	if marketingStateSnapshot(t, f.db) != before {
		t.Fatal("failed commit retained a quote consumption, reservation, task event, run/job, outbox or receipt")
	}
	if _, err := f.db.Exec(`DROP FUNCTION reject_confirmation_commit() CASCADE`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "commit-guard-action"); err != nil {
			t.Fatal("original action did not recover after commit failure", err)
		}
	}
	var reservations, runs, receipts int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM workflow_runs),(SELECT count(*) FROM workflow_submission_receipts)`).Scan(&reservations, &runs, &receipts); err != nil {
		t.Fatal(err)
	}
	if reservations != 1 || runs != 1 || receipts != 1 {
		t.Fatal("commit recovery duplicated accounting/execution", reservations, runs, receipts)
	}
}
