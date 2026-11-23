package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/assets/facts"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"encoding/json"
	"github.com/pquerna/otp/totp"
	"net/url"
	"strings"
	"testing"
)

func TestMarketingTotalBudgetReusesReservationAndFreezesParameters(t *testing.T) {
	f, req, admitted, _ := confirmationFixture(t)
	ctx := context.Background()
	parameters, e := platformconfigstore.NewService(f.transactions, f.now)
	if e != nil {
		t.Fatal(e)
	}
	f.service.parameters = parameters
	if e = f.service.billing.Grant(ctx, f.session, f.wid, "budget-grant", 1000); e != nil {
		t.Fatal(e)
	}
	req.ID = "marketing-budget-total"
	req.Quantity = "3"
	req.Scope = json.RawMessage(`{"kind":"marketing_total"}`)
	if _, e = f.service.CreateQuote(ctx, f.session, req); e != nil {
		t.Fatal(e)
	}
	if e = f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "budget-confirm"); e != nil {
		t.Fatal(e)
	}
	budget, e := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if e != nil || budget.Revision != "1" || budget.MaxCredits != "30" || len(budget.ParameterSnapshot) == 0 {
		t.Fatal(budget, e)
	}
	in := creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: storyboardContent()}
	doc, e := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, in)
	if e != nil {
		t.Fatal(e)
	}
	doc, e = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0"})
	if e != nil {
		t.Fatal(e)
	}
	release, e := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Key: "production"})
	if e != nil || release.ID == "" {
		t.Fatal(release, e)
	}
	again, e := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Key: "another-key"})
	if e != nil || again.ID != release.ID {
		t.Fatal("same revision duplicated", again, e)
	}
	balance, e := billingstore.NewService(f.transactions, f.now).GetBalance(ctx, f.session, f.wid)
	if e != nil || balance.Reserved != 30 {
		t.Fatal("covered production reserved again", balance, e)
	}
}

func TestMarketingBudgetPublicationFreezesExistingAndRefreshesNewQuotes(t *testing.T) {
	f, request, admitted, _ := confirmationFixture(t)
	ctx := context.Background()
	parameters, err := platformconfigstore.NewService(f.transactions, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.service.parameters = parameters
	if err = f.service.billing.Grant(ctx, f.session, f.wid, "publication-grant", 1000); err != nil {
		t.Fatal(err)
	}
	request.ID = "before-publication"
	request.Quantity = "3"
	request.Scope = json.RawMessage(`{"kind":"marketing_total"}`)
	if _, err = f.service.CreateQuote(ctx, f.session, request); err != nil {
		t.Fatal(err)
	}
	if err = f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, request.ID, "publication-confirm"); err != nil {
		t.Fatal(err)
	}
	readParameters := func(quoteID string) platformconfig.OperationParameterSnapshot {
		t.Helper()
		var snapshot struct {
			Parameters platformconfig.OperationParameterSnapshot `json:"parameterSnapshot"`
		}
		if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			row, err := billingstore.New(tx).ReadQuote(ctx, f.wid, quoteID, false)
			if err != nil {
				return err
			}
			return json.Unmarshal(row.Snapshot, &snapshot)
		}); err != nil {
			t.Fatal(err)
		}
		return snapshot.Parameters
	}
	before := readParameters(request.ID)
	if before["marketing_regeneration"].Version != "1" {
		t.Fatal("initial quote did not freeze published parameters", before)
	}
	admin, err := identity.New(identityinfra.Configure(f.db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("I", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", OperatorRef: "synthetic-budget-publication", Now: f.now}))
	if err != nil {
		t.Fatal(err)
	}
	enrollment, err := admin.ProvisionAdmin(ctx, "budget-operator@example.test", "budget-publication-fixture-only", []string{identity.PermissionOperationRead, identity.PermissionOperationConfigure})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE admin_users SET email_verified_at=$1 WHERE id=$2`, f.now(), enrollment.UserID); err != nil {
		t.Fatal(err)
	}
	enrollmentURL, err := url.Parse(enrollment.URI)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(enrollmentURL.Query().Get("secret"), f.now())
	if err != nil {
		t.Fatal(err)
	}
	operator, _, err := admin.Login(ctx, identity.Admin, "budget-operator@example.test", "budget-publication-fixture-only", code, "budget-publication")
	if err != nil {
		t.Fatal(err)
	}
	newValue := json.RawMessage(`{"script":3,"storyboard":3,"storyboardImage":2,"voicePreview":2,"shotVideo":0}`)
	draft, err := parameters.SaveOperationParameterDraft(ctx, operator, "marketing_regeneration", "1", newValue, "合成参数发布回归")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parameters.PublishOperationParameter(ctx, operator, draft.Key, draft.Version); err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.CreateQuote(ctx, f.session, request); err != nil {
		t.Fatal("old quote replay failed after publication", err)
	}
	if got := readParameters(request.ID); got["marketing_regeneration"].Version != "1" || string(got["marketing_regeneration"].Value) != string(before["marketing_regeneration"].Value) {
		t.Fatal("publication changed existing quote", got)
	}
	request.ID = "after-publication"
	request.ConfirmationID = ""
	if _, err = f.service.CreateQuote(ctx, f.session, request); err != nil {
		t.Fatal(err)
	}
	if got := readParameters(request.ID); got["marketing_regeneration"].Version != "2" {
		t.Fatal("new quote did not use published parameters", got)
	}
	assertRegeneration := func(snapshot platformconfig.OperationParameterSnapshot, expected [5]int) {
		t.Helper()
		var value struct {
			Script          int `json:"script"`
			Storyboard      int `json:"storyboard"`
			StoryboardImage int `json:"storyboardImage"`
			VoicePreview    int `json:"voicePreview"`
			ShotVideo       int `json:"shotVideo"`
		}
		if err := json.Unmarshal(snapshot["marketing_regeneration"].Value, &value); err != nil {
			t.Fatal(err)
		}
		if actual := [5]int{value.Script, value.Storyboard, value.StoryboardImage, value.VoicePreview, value.ShotVideo}; actual != expected {
			t.Fatal("wrong frozen regeneration allowances", actual)
		}
	}
	assertRegeneration(readParameters(request.ID), [5]int{3, 3, 2, 2, 0})
	content := storyboardContent()
	content.DurationMs = "4000"
	content.Shots[0].EndMs = "4000"
	document, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: document.Revision, ExpectedProjectRevision: "0"}); err != nil {
		t.Fatal(err)
	}
	increment, err := f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: document.Revision, ExpectedProjectRevision: "0", Key: "publication-increment"})
	if err != nil || increment.AdditionalCredits != "10" || increment.QuoteID == "" {
		t.Fatal(increment, err)
	}
	if got := readParameters(increment.QuoteID); got["marketing_regeneration"].Version != "2" {
		t.Fatal("increment quote reused obsolete parameters", got)
	}
	assertRegeneration(readParameters(increment.QuoteID), [5]int{3, 3, 2, 2, 0})

	reviewIncrement := func(wantQuote string) {
		t.Helper()
		var review facts.QuoteReview
		err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			if _, _, err := f.creation.LoadProject(ctx, creationstore.New(tx, creationstore.References{}), f.wid, f.project, true); err != nil {
				return err
			}
			var err error
			review, err = (projectQuoteStore{tx: tx, projects: f.creation}).ReviewProjectQuotes(ctx, f.wid, f.project, 1, f.now())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if wantQuote == "" {
			if len(review.Scopes) != 0 {
				t.Fatal("consumed increment remained stale", review)
			}
			return
		}
		if len(review.Scopes) != 1 || review.Scopes[0].Kind != "marketing_increment" || review.Scopes[0].QuoteID != wantQuote || review.Scopes[0].VideoTaskID != admitted.VideoTaskID {
			t.Fatal("increment scope lost its original identity or selected an obsolete quote", review)
		}
	}
	reviewIncrement(increment.QuoteID)
	draft, err = parameters.SaveOperationParameterDraft(ctx, operator, "marketing_regeneration", "2", json.RawMessage(`{"script":4,"storyboard":4,"storyboardImage":3,"voicePreview":3,"shotVideo":0}`), "再次发布合成参数")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parameters.PublishOperationParameter(ctx, operator, draft.Key, draft.Version); err != nil {
		t.Fatal(err)
	}
	quoteInput := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: document.Revision, ExpectedProjectRevision: "0", Key: "publication-increment"}
	if replay, err := f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, quoteInput); err != nil || replay.QuoteID != increment.QuoteID {
		t.Fatal("publication replaced an existing increment quote", replay, err)
	}
	if got := readParameters(increment.QuoteID); got["marketing_regeneration"].Version != "2" {
		t.Fatal("replay changed increment parameter version", got)
	}
	assertRegeneration(readParameters(increment.QuoteID), [5]int{3, 3, 2, 2, 0})
	quoteInput.Key = "new-publication-increment"
	latest, err := f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, quoteInput)
	if err != nil || latest.QuoteID == increment.QuoteID || readParameters(latest.QuoteID)["marketing_regeneration"].Version != "3" {
		t.Fatal("fresh increment did not use latest publication", latest, err)
	}
	assertRegeneration(readParameters(latest.QuoteID), [5]int{4, 4, 3, 3, 0})
	reviewIncrement(latest.QuoteID)
	production := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: document.Revision, ExpectedProjectRevision: "0", Key: "publication-release", QuoteID: increment.QuoteID}
	readFacts := func() [5]int {
		t.Helper()
		var counts [5]int
		err := f.db.QueryRow(`SELECT
 (SELECT count(*) FROM workflow_jobs j JOIN workflow_runs r ON r.workspace_id=j.workspace_id AND r.id=j.run_id WHERE r.workspace_id=$1 AND r.video_task_id=$2),
 (SELECT count(*) FROM workflow_storyboard_releases WHERE workspace_id=$1 AND video_task_id=$2),
 (SELECT count(*) FROM workflow_storyboard_actions a JOIN workflow_storyboard_releases r ON r.workspace_id=a.workspace_id AND r.id=a.release_id WHERE r.workspace_id=$1 AND r.video_task_id=$2),
 (SELECT count(*) FROM workflow_outbox o JOIN workflow_runs r ON r.workspace_id=o.workspace_id AND r.id=o.run_id WHERE r.workspace_id=$1 AND r.video_task_id=$2),
 (SELECT count(*) FROM billing_marketing_grants g JOIN billing_marketing_budgets b ON b.workspace_id=g.workspace_id AND b.id=g.budget_id WHERE b.workspace_id=$1 AND b.video_task_id=$2)`, f.wid, admitted.VideoTaskID).Scan(&counts[0], &counts[1], &counts[2], &counts[3], &counts[4])
		if err != nil {
			t.Fatal(err)
		}
		return counts
	}
	beforeFailure := readFacts()
	if _, err = f.db.Exec(`CREATE FUNCTION reject_publication_release() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_T44_RELEASE_FAILURE'; END $$; CREATE TRIGGER reject_publication_release BEFORE INSERT ON workflow_storyboard_releases FOR EACH ROW EXECUTE FUNCTION reject_publication_release()`); err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, production); err == nil || !strings.Contains(err.Error(), "SYNTHETIC_T44_RELEASE_FAILURE") {
		t.Fatal("expected injected release write failure", err)
	}
	if facts := readFacts(); facts != beforeFailure {
		t.Fatal("failed release left execution or budget facts", beforeFailure, facts)
	}
	if balance, err := f.service.billing.GetBalance(ctx, f.session, f.wid); err != nil || balance.Reserved != 30 {
		t.Fatal("failed release retained increment reservation", balance, err)
	}
	if budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, admitted.VideoTaskID); err != nil || budget.Revision != "1" || budget.MaxCredits != "30" {
		t.Fatal("failed release changed confirmed budget", budget, err)
	}
	var quoteStatus string
	if err = f.db.QueryRow(`SELECT quote_status FROM billing_units WHERE workspace_id=$1 AND business_key=$2`, f.wid, "quote:"+increment.QuoteID).Scan(&quoteStatus); err != nil || quoteStatus != "open" {
		t.Fatal("failed release consumed increment quote", quoteStatus, err)
	}
	if _, err = f.db.Exec(`DROP TRIGGER reject_publication_release ON workflow_storyboard_releases`); err != nil {
		t.Fatal(err)
	}
	release, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, production)
	if err != nil || release.ID == "" {
		t.Fatal("increment confirmation did not release production", release, err)
	}
	if replay, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, production); err != nil || replay.ID != release.ID {
		t.Fatal("increment retry duplicated production", replay, err)
	}
	expectedFacts := beforeFailure
	for index := range expectedFacts {
		expectedFacts[index]++
	}
	if facts := readFacts(); facts != expectedFacts {
		t.Fatal("release recovery did not create exactly one set of facts", expectedFacts, facts)
	}
	balance, err := f.service.billing.GetBalance(ctx, f.session, f.wid)
	if err != nil || balance.Reserved != 40 {
		t.Fatal("increment reserved more than uncovered ten Credits", balance, err)
	}
	budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil {
		t.Fatal(err)
	}
	var frozen platformconfig.OperationParameterSnapshot
	if err = json.Unmarshal(budget.ParameterSnapshot, &frozen); err != nil || frozen["marketing_regeneration"].Version != "1" || budget.MaxCredits != "40" {
		t.Fatal("new quote changed confirmed budget parameters", budget, err)
	}
	assertRegeneration(frozen, [5]int{2, 2, 1, 1, 0})
	reviewIncrement("")
}
