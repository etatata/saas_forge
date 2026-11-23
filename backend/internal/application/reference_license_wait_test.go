package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func referenceWaitLicense(t *testing.T, f *admissionFixture) *atomic.Int64 {
	t.Helper()
	ctx := context.Background()
	clock := &atomic.Int64{}
	clock.Store(f.now().Unix())
	f.service.now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), objects, filevault.DockerValidator{Image: "synthetic-unused-validator"}, f.now)
	_, version := workMetadataFileFixture(t, *f)
	if _, err = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: version, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Minute).Format(time.RFC3339), EvidenceRef: "synthetic:reference-wait"}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.assets.AddProjectLicenseRequirement(ctx, f.session, f.wid, f.project, assets.LicenseRequirement{SubjectType: "file", SubjectID: version, Purpose: "marketing", Region: "CN"}); err != nil {
		t.Fatal(err)
	}
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, "0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, "0"); err != nil {
		t.Fatal(err)
	}
	return clock
}
func holdReferencePolicyRow(t *testing.T, ctx context.Context, f admissionFixture, table, id string) (func(), func()) {
	t.Helper()
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	var pid int
	if err = tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if table != "billing_marketing_budgets" && table != "workflow_dags" {
		t.Fatal("unexpected fixture table")
	}
	if _, err = tx.ExecContext(ctx, `SELECT id FROM `+table+` WHERE id=$1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	release := func() {
		if e := tx.Rollback(); e != nil && !errors.Is(e, sql.ErrTxDone) {
			t.Fatal(e)
		}
	}
	wait := func() {
		for {
			var n int
			if e := f.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))`, pid).Scan(&n); e != nil {
				t.Fatal(e)
			}
			if n > 0 {
				return
			}
			if ctx.Err() != nil {
				t.Fatal(ctx.Err())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	return release, wait
}
func TestStoryboardReleaseRevalidatesLicenseAfterBudgetWait(t *testing.T) {
	f, quote, admitted, _ := confirmationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	parameters, err := platformconfigstore.NewService(f.transactions, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.service.parameters = parameters
	if err = f.service.billing.Grant(ctx, f.session, f.wid, "reference-budget-grant", 1000); err != nil {
		t.Fatal(err)
	}
	quote.ID = "reference-budget-quote"
	quote.Quantity = "3"
	quote.Scope = json.RawMessage(`{"kind":"marketing_total"}`)
	if _, err = f.service.CreateQuote(ctx, f.session, quote); err != nil {
		t.Fatal(err)
	}
	if err = f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, "reference-budget-confirm"); err != nil {
		t.Fatal(err)
	}
	budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: storyboardContent()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0"}); err != nil {
		t.Fatal(err)
	}
	clock := referenceWaitLicense(t, &f)
	before := marketingStateSnapshot(t, f.db)
	release, wait := holdReferencePolicyRow(t, ctx, f, "billing_marketing_budgets", budget.ID)
	done := make(chan error, 1)
	go func() {
		_, e := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Key: "reference-after-budget-wait"})
		done <- e
	}()
	wait()
	clock.Add(120)
	release()
	var blocked *assets.LicenseBlockedError
	if err = <-done; !errors.As(err, &blocked) {
		t.Fatal("license expired during actual budget lock wait was accepted", err)
	}
	if after := marketingStateSnapshot(t, f.db); after != before {
		t.Fatal("late license denial left production or budget facts")
	}
}
func TestDAGRecoveryRevalidatesLicenseAfterGraphWait(t *testing.T) {
	f, _, graph, _, _, _ := failedDAGFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if out := reconcileTask(t, f, graph.Scope.TaskID, TaskOutcomeTrigger{}); out.Status != "failed" {
		t.Fatal("source DAG did not fail the task", out)
	}
	clock := referenceWaitLicense(t, &f)
	before := dagSnapshot(t, f)
	release, wait := holdReferencePolicyRow(t, ctx, f, "workflow_dags", graph.ID)
	done := make(chan error, 1)
	go func() {
		_, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: graph.ID, ActionID: identity.NewID(), SourceCycle: 1}, reusableLocalCheckpoint)
		done <- err
	}()
	wait()
	clock.Add(120)
	release()
	var blocked *assets.LicenseBlockedError
	if err := <-done; !errors.As(err, &blocked) {
		t.Fatal("license expired during actual graph lock wait was accepted", err)
	}
	if after := dagSnapshot(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("late license denial left recovery facts")
	}
}
