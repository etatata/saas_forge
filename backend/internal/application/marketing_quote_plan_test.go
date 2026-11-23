package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"encoding/json"
	"errors"
	"github.com/pquerna/otp/totp"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMarketingFirstQuoteUsesReviewedPublishedPlanAndReservesOnce(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	f.service.billing = billingstore.NewService(f.transactions, f.now)
	parameters, err := platformconfigstore.NewService(f.transactions, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.service.parameters = parameters
	draft := f.save(t, "before-plan", "合成营销输入", "0")
	old, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "before-plan"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, old.VideoTaskID); !errors.Is(err, creation.ErrUnavailable) {
		t.Fatal("missing configuration accepted", err)
	}
	actor, err := catalogtest.Admin(ctx, f.db, "plan-fixture@example.test")
	if err != nil {
		t.Fatal(err)
	}
	tiers := map[string]catalogtest.ChainIDs{}
	for _, item := range []struct{ stage, code, unit string }{{"script", "script.generate", "request"}, {"keyframe", "image.generate", "image"}, {"video", "video.image_to_video", "second"}} {
		spec := json.RawMessage(`{}`)
		if item.stage == "keyframe" {
			spec = json.RawMessage(`{"width":928,"height":1664}`)
		}
		tiers[item.stage], err = catalogtest.Publish(ctx, f.db, actor, catalogtest.Chain{Capability: item.code, CapabilitySpec: catalogtest.ExecutionSpec(item.code), TierSpec: spec, Unit: item.unit, CapabilityPublished: true, Route: true, Price: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	plan := catalog.MarketingPlan{AspectRatio: "9:16", Resolution: "720p", DurationMs: "6000", MaxShots: 2, MaxKeyframes: 4, ScriptTierID: tiers["script"].TierID, KeyframeTierID: tiers["keyframe"].TierID, VideoTierID: tiers["video"].TierID}
	raw, _ := json.Marshal(plan)
	version := identity.NewID()
	if _, err = f.db.Exec(`INSERT INTO platform_skill_versions(id,skill_id,version,workflow,display,inputs,confirmations,created_by,created_at,marketing_plan) SELECT $1,skill_id,version+1,workflow,display,inputs,confirmations,$2,$3,$4 FROM platform_skill_versions WHERE skill_id=$5 AND version=1`, version, actor, f.now(), raw, f.skillID); err != nil {
		t.Fatal(err)
	}
	for i, stage := range []string{"script", "keyframe", "video"} {
		if _, err = f.db.Exec(`INSERT INTO platform_skill_version_capabilities(skill_version_id,capability_id,position) VALUES($1,$2,$3)`, version, tiers[stage].CapabilityID, i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = f.db.Exec(`UPDATE platform_skill_versions SET state='published',published_by=$1,published_at=$2 WHERE id=$3`, actor, f.now(), version); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE platform_skills SET latest_version=2,published_version_id=$1,revision=revision+1 WHERE id=$2`, version, f.skillID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, old.VideoTaskID); !errors.Is(err, creation.ErrUnavailable) {
		t.Fatal("request rebound to new skill version", err)
	}
	draft = f.save(t, "with-plan", "合成新营销输入", "0")
	admitted, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "with-plan"})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil || summary.Plan.MaxShots != 2 || summary.SkillVersionID != version || len(summary.Digest) != 64 {
		t.Fatal(summary, err)
	}
	if _, err = f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, "forged-summary", "total"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("unreviewed summary accepted", err)
	}
	quote, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, summary.Digest, "total")
	if err != nil || quote.MaxCredits != "110" || len(quote.Lines) != 3 {
		t.Fatal(quote, err)
	}
	again, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, summary.Digest, "total")
	if err != nil || again.QuoteID != quote.QuoteID || again.ExpiresAt != quote.ExpiresAt {
		t.Fatal("quote replay changed", again, err)
	}
	if _, err = f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, strings.Repeat("b", 64), "total"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("action key changed digest", err)
	}
	if _, err = f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, old.VideoTaskID, summary.Digest, "total"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("action key changed task", err)
	}
	// Publishing larger skill ceilings affects a new request, never this task.
	larger := plan
	larger.DurationMs = "12000"
	larger.MaxShots = 4
	larger.MaxKeyframes = 8
	largerRaw, _ := json.Marshal(larger)
	largerVersion := identity.NewID()
	if _, err = f.db.Exec(`INSERT INTO platform_skill_versions(id,skill_id,version,workflow,display,inputs,confirmations,created_by,created_at,marketing_plan) SELECT $1,skill_id,3,workflow,display,inputs,confirmations,$2,$3,$4 FROM platform_skill_versions WHERE id=$5`, largerVersion, actor, f.now(), largerRaw, version); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`INSERT INTO platform_skill_version_capabilities(skill_version_id,capability_id,position) SELECT $1,capability_id,position FROM platform_skill_version_capabilities WHERE skill_version_id=$2`, largerVersion, version); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE platform_skill_versions SET state='published',published_by=$1,published_at=$2 WHERE id=$3`, actor, f.now(), largerVersion); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE platform_skills SET latest_version=3,published_version_id=$1,revision=revision+1 WHERE id=$2`, largerVersion, f.skillID); err != nil {
		t.Fatal(err)
	}
	unchanged, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil || unchanged.SkillVersionID != version || unchanged.Plan.DurationMs != "6000" || unchanged.Plan.MaxShots != 2 || unchanged.Plan.MaxKeyframes != 4 || unchanged.Digest != summary.Digest {
		t.Fatal("larger publication changed old request", unchanged, err)
	}
	newInput := f.save(t, "larger-plan-input", "新请求使用更大上限", "0")
	newRequest, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: newInput.ID, Revision: newInput.Revision, Key: "larger-plan-request"})
	if err != nil {
		t.Fatal(err)
	}
	newSummary, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, newRequest.VideoTaskID)
	if err != nil || newSummary.SkillVersionID != largerVersion || newSummary.Plan.DurationMs != "12000" || newSummary.Plan.MaxShots != 4 || newSummary.Plan.MaxKeyframes != 8 {
		t.Fatal("new request lost new plan", newSummary, err)
	}
	// Real new price version: the existing quote stays at 110 while a fresh
	// reviewed plan uses script 20 + four images 40 + six video seconds 60.
	priceVersion := identity.NewID()
	if _, err = f.db.Exec(`INSERT INTO platform_tier_price_versions(id,price_id,version,credits_per_unit,unit,created_by,created_at) SELECT $1,price_id,version+1,20,unit,$2,$3 FROM platform_tier_price_versions WHERE id=$4`, priceVersion, actor, f.now(), tiers["script"].PriceVersionID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE platform_tier_price_versions SET state='published',published_by=$1,published_at=$2 WHERE id=$3`, actor, f.now(), priceVersion); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE platform_tier_prices SET latest_version=2,published_version_id=$1,revision=revision+1 WHERE id=$2`, priceVersion, tiers["script"].PriceID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, summary.Digest, "stale-price"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale price digest accepted", err)
	}
	fresh, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil || fresh.Digest == summary.Digest {
		t.Fatal("price publication not reflected", fresh, err)
	}
	publishMarketingPlanRegeneration(t, f)
	if _, err = f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, fresh.Digest, "stale-parameter"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale allowance digest accepted", err)
	}
	fresh, err = f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil || fresh.RegenerationVersion != "2" {
		t.Fatal(fresh, err)
	}
	newQuote, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, fresh.Digest, "new-total")
	if err != nil || newQuote.MaxCredits != "120" {
		t.Fatal(newQuote, err)
	}
	again, err = f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, summary.Digest, "total")
	if err != nil || again.MaxCredits != "110" || again.Summary.RegenerationVersion != "1" {
		t.Fatal("publication repriced original quote", again, err)
	}
	balance, err := f.service.billing.GetBalance(ctx, f.session, f.wid)
	if err != nil || balance.Reserved != 0 {
		t.Fatal("summary/quote charged", balance, err)
	}
	if err = f.service.billing.Grant(ctx, f.session, f.wid, "plan-grant", 1000); err != nil {
		t.Fatal(err)
	}
	checkMarketingConfirmationAtomicity(t, f, admitted.VideoTaskID, quote.QuoteID)
	if err = f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, quote.QuoteID, "confirm-total"); err != nil {
		t.Fatal(err)
	}
	if err = f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, quote.QuoteID, "confirm-total-again"); err != nil {
		t.Fatal(err)
	}
	balance, err = f.service.billing.GetBalance(ctx, f.session, f.wid)
	if err != nil || balance.Reserved != 110 {
		t.Fatal("total reservation not exactly once", balance, err)
	}
	budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil || budget.SourceDigest != summary.Digest || budget.MaxCredits != "110" {
		t.Fatal(budget, err)
	}
	f.service.now = func() time.Time { return f.now().Add(time.Hour) }
	if err = f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, admitted.VideoTaskID, quote.QuoteID, "confirm-total"); err != nil {
		t.Fatal("successful confirmation was not restored before expiry", err)
	}
	t.Run("expired first quote resumes the same task", func(t *testing.T) {
		f.service.now = f.now
		draft := f.save(t, "return-after-wait", "合成超期续作", "0")
		request, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "return-after-wait"})
		if err != nil {
			t.Fatal(err)
		}
		task := request.VideoTaskID
		oldSummary, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, task)
		if err != nil {
			t.Fatal(err)
		}
		oldQuote, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, oldSummary.Digest, "before-expiry")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			store := creationstore.New(tx, creationstore.References{})
			now, err := store.DBNow(ctx)
			if err != nil {
				return err
			}
			return recordTaskWaitTx(ctx, tx, waitTestClock{store, now.Add(-72*time.Hour + 4*time.Second)}, f.wid, task, creation.WaitForQuote)
		}); err != nil {
			t.Fatal(err)
		}
		before := confirmationMoneySnapshot(t, f)
		waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		release, blocked := holdConfirmationWallet(t, waitCtx, f)
		done := make(chan error, 1)
		go func() {
			done <- f.service.ConfirmMarketingTotalQuote(waitCtx, f.session, f.wid, f.project, task, oldQuote.QuoteID, "blocked-at-deadline")
		}()
		blocked(waitCtx, 1)
		if _, err := f.db.ExecContext(waitCtx, `SELECT pg_sleep(GREATEST(0,EXTRACT(epoch FROM expires_at-clock_timestamp()))+0.02)
 FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2`, f.wid, task); err != nil {
			t.Fatal(err)
		}
		release()
		if err := <-done; !errors.Is(err, billing.ErrQuoteExpired) {
			t.Fatalf("confirmation crossed the wait deadline while blocked on the wallet: %v", err)
		}
		if got := confirmationMoneySnapshot(t, f); got != before {
			t.Fatal("late confirmation retained funds or execution")
		}
		if err := f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, oldQuote.QuoteID, "at-deadline"); !errors.Is(err, billing.ErrQuoteExpired) {
			t.Fatalf("overdue quote confirmed ahead of the worker: %v", err)
		}
		if _, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, oldSummary.Digest, "overdue-review"); !errors.Is(err, billing.ErrQuoteExpired) {
			t.Fatalf("overdue quote review stayed usable: %v", err)
		}
		worker := NewTaskNotifications(f.transactions)
		releaseProject, _ := holdConfirmationWallet(t, waitCtx, f, true)
		if processed, err := worker.ProcessNext(waitCtx); err != nil || processed {
			t.Fatal("worker did not skip a project currently in use", processed, err)
		}
		releaseProject()
		if processed, err := worker.ProcessNext(ctx); err != nil || !processed {
			t.Fatal("worker missed the overdue wait", processed, err)
		}
		if processed, err := worker.ProcessNext(ctx); err != nil || processed {
			t.Fatal("worker processed the expired wait twice", processed, err)
		}
		updated, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, task)
		if err != nil || updated.VideoTaskID != task || updated.Digest == oldSummary.Digest {
			t.Fatalf("expired task did not offer a fresh review: %+v, %v", updated, err)
		}
		if _, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, oldSummary.Digest, "stale-review"); !errors.Is(err, identity.ErrConflict) {
			t.Fatalf("stale review resumed the task: %v", err)
		}
		if _, err := f.db.Exec(`CREATE FUNCTION reject_wait_return_quote() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'SYNTHETIC_WAIT_RETURN_QUOTE_FAILURE'; END $$;
 CREATE TRIGGER reject_wait_return_quote BEFORE INSERT ON billing_units FOR EACH ROW EXECUTE FUNCTION reject_wait_return_quote()`); err != nil {
			t.Fatal(err)
		}
		_, returnErr := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, updated.Digest, "return-to-task")
		if _, err := f.db.Exec(`DROP TRIGGER reject_wait_return_quote ON billing_units; DROP FUNCTION reject_wait_return_quote()`); err != nil {
			t.Fatal(err)
		}
		if returnErr == nil || !strings.Contains(returnErr.Error(), "SYNTHETIC_WAIT_RETURN_QUOTE_FAILURE") {
			t.Fatalf("fixture did not fail at quote insertion: %v", returnErr)
		}
		renewed, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, updated.Digest, "return-to-task")
		if err != nil || renewed.QuoteID == oldQuote.QuoteID {
			t.Fatalf("reviewed renewal did not create a fresh quote: %+v, %v", renewed, err)
		}
		replay, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, updated.Digest, "return-to-task")
		if err != nil || replay.QuoteID != renewed.QuoteID {
			t.Fatalf("renewal did not replay the same quote: %+v, %v", replay, err)
		}
		if _, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, oldSummary.Digest, "stale-after-return"); !errors.Is(err, identity.ErrConflict) {
			t.Fatalf("previous wait review became valid again: %v", err)
		}
		if processed, err := worker.ProcessNext(ctx); err != nil || processed {
			t.Fatal("worker treated the return event as a scoped notification", processed, err)
		}
		if err := f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, oldQuote.QuoteID, "stale-confirm"); !errors.Is(err, billing.ErrQuoteExpired) {
			t.Fatalf("old quote still confirmed after renewal: %v", err)
		}
		checkMarketingQuoteRejectsStaleWaitRevision(t, f, task, renewed)
		if err := f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, renewed.QuoteID, "renewed-confirm"); err != nil {
			t.Fatal(err)
		}
		var runs, waits int
		if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_runs WHERE video_task_id=$1),
 (SELECT count(*) FROM creation_task_waits WHERE video_task_id=$1)`, task).Scan(&runs, &waits); err != nil || runs != 1 || waits != 2 {
			t.Fatalf("renewal did not use the original task and its history: %d, %d, %v", runs, waits, err)
		}
	})
	t.Run("operations supplement requires a new first quote", func(t *testing.T) {
		checkTaskInputSupplementQuote(t, f)
	})
	checkMarketingProductionPlanBounds(t, f, admitted.VideoTaskID)
}

func checkMarketingQuoteRejectsStaleWaitRevision(t *testing.T, f admissionFixture, task string, current MarketingTotalQuote) {
	t.Helper()
	ctx := context.Background()
	stale := QuoteRequest{ID: "other-wait-revision", WorkspaceID: f.wid, ProjectRef: f.project}
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		store := billingstore.New(tx)
		binding, err := f.service.billing.QuoteContextTx(ctx, store, f.wid, current.QuoteID)
		if err != nil {
			return err
		}
		var scope marketingQuoteScope
		if err := json.Unmarshal(binding.Scope, &scope); err != nil {
			return err
		}
		// The intervening task revision has no quote deadline. The current
		// intent alone must not make a quote for that revision usable.
		scope.FirstQuoteWaitRevision--
		stale.Scope, err = json.Marshal(scope)
		stale.ConfirmationID = binding.ConfirmationID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, line := range current.Lines {
		stale.Lines = append(stale.Lines, QuoteLineRequest{Key: line.Key, TierID: line.TierID, Quantity: line.Quantity, MaxQuantity: line.MaxQuantity, Scope: line.Scope})
	}
	if _, err := f.service.CreateQuote(ctx, f.session, stale); err != nil {
		t.Fatal("seed a stored quote carrying the wrong wait revision", err)
	}
	before := confirmationMoneySnapshot(t, f)
	if err := f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, stale.ID, "other-wait-confirm"); !errors.Is(err, billing.ErrQuoteExpired) {
		t.Fatalf("noncurrent quote revision with no deadline was usable: %v", err)
	}
	if after := confirmationMoneySnapshot(t, f); after != before {
		t.Fatal("rejected quote changed funds or execution")
	}
}

func publishMarketingPlanRegeneration(t *testing.T, f admissionFixture) {
	t.Helper()
	ctx := context.Background()
	auth, err := identity.New(identityinfra.Configure(f.db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("I", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", OperatorRef: "synthetic-plan-publication", Now: f.now}))
	if err != nil {
		t.Fatal(err)
	}
	e, err := auth.ProvisionAdmin(ctx, "plan-operator@example.test", "plan-publication-fixture-only", []string{identity.PermissionOperationRead, identity.PermissionOperationConfigure})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE admin_users SET email_verified_at=$1 WHERE id=$2`, f.now(), e.UserID); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(e.URI)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(u.Query().Get("secret"), f.now())
	if err != nil {
		t.Fatal(err)
	}
	op, _, err := auth.Login(ctx, identity.Admin, "plan-operator@example.test", "plan-publication-fixture-only", code, "plan-publication")
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.service.parameters.SaveOperationParameterDraft(ctx, op, "marketing_regeneration", "1", json.RawMessage(`{"script":3,"storyboard":3,"storyboardImage":2,"voicePreview":2,"shotVideo":0}`), "合成报价参数验证")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.parameters.PublishOperationParameter(ctx, op, d.Key, d.Version); err != nil {
		t.Fatal(err)
	}
}

func checkMarketingConfirmationAtomicity(t *testing.T, f admissionFixture, task, quote string) {
	t.Helper()
	snapshot := func() string { return marketingStateSnapshot(t, f.db) }
	for _, table := range []string{"billing_marketing_budgets", "billing_marketing_grants", "workflow_runs", "workflow_jobs", "workflow_outbox", "workflow_submission_receipts"} {
		t.Run("marketing_rollback_"+table, func(t *testing.T) {
			before := snapshot()
			if _, err := f.db.Exec(`CREATE FUNCTION reject_marketing_confirm() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_MARKETING_CONFIRM_FAILURE'; END $$; CREATE TRIGGER reject_marketing_confirm BEFORE INSERT ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION reject_marketing_confirm()`); err != nil {
				t.Fatal(err)
			}
			err := f.service.ConfirmMarketingTotalQuote(context.Background(), f.session, f.wid, f.project, task, quote, "atomic-total")
			if _, dropErr := f.db.Exec(`DROP FUNCTION reject_marketing_confirm() CASCADE`); dropErr != nil {
				t.Fatal(dropErr)
			}
			if err == nil || !strings.Contains(err.Error(), "SYNTHETIC_MARKETING_CONFIRM_FAILURE") {
				t.Fatal("failure point not reached", table, err)
			}
			if snapshot() != before {
				t.Fatal("marketing confirmation left partial facts", table)
			}
		})
	}
}

func checkMarketingProductionPlanBounds(t *testing.T, f admissionFixture, task string) {
	t.Helper()
	completeSyntheticPreview(t, f, task, nil)
	ctx := context.Background()
	revision := "0"
	for _, kind := range []string{"aspect", "resolution", "duration", "shots"} {
		c := storyboardContent()
		switch kind {
		case "aspect":
			c.AspectRatio = "16:9"
		case "resolution":
			c.Resolution = "1080p"
		case "duration":
			c.DurationMs = "7000"
			c.Shots[0].EndMs = "7000"
		case "shots":
			c.Shots[0].EndMs = "1000"
			c.Shots = append(c.Shots, creation.StoryboardShot{ID: "shot-b", Title: "合成", StartMs: "1000", EndMs: "2000", CharacterIDs: []string{}}, creation.StoryboardShot{ID: "shot-c", Title: "合成", StartMs: "2000", EndMs: "3000", CharacterIDs: []string{}})
		}
		d, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: revision, ExpectedProjectRevision: "0", Content: c})
		if err != nil {
			t.Fatal(kind, err)
		}
		d, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: d.Revision, ExpectedProjectRevision: "0"})
		if err != nil {
			t.Fatal(kind, err)
		}
		revision = d.Revision
		in := StoryboardProductionInput{VideoTaskID: task, ExpectedRevision: revision, ExpectedProjectRevision: "0", Key: "bound-" + kind}
		before := marketingStateSnapshot(t, f.db)
		if _, err = f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, in); !errors.Is(err, identity.ErrConflict) {
			t.Fatal("frozen plan bypassed", kind, err)
		}
		if after := marketingStateSnapshot(t, f.db); after != before {
			t.Fatal("bound rejection mutated state", kind)
		}
	}
}

func marketingStateSnapshot(t *testing.T, db *sql.DB) string {
	t.Helper()
	tables := []string{"creation_video_tasks", "creation_task_events", "billing_units", "billing_wallets", "billing_reservations", "billing_credit_grant_lots", "billing_credit_allocations", "billing_ledger", "billing_ledger_allocations", "billing_transaction_groups", "billing_dispatch_outbox", "billing_marketing_budgets", "billing_marketing_grants", "workflow_runs", "workflow_jobs", "workflow_outbox", "workflow_submissions", "workflow_submission_receipts"}
	facts := map[string]json.RawMessage{}
	for _, table := range tables {
		var raw []byte
		if err := db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb) FROM ` + table + ` t`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		facts[table] = raw
	}
	raw, _ := json.Marshal(facts)
	return string(raw)
}
