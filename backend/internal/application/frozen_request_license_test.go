package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func frozenRequestLicenseFixture(t *testing.T) (admissionFixture, QuoteRequest, assets.License) {
	t.Helper()
	f := admissionFixtureFor(t)
	ctx := context.Background()
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	// Only metadata and license transactions are exercised; no decoder or byte read.
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), objects, filevault.DockerValidator{Image: "synthetic-unused-validator"}, f.now)
	fileID, version := identity.NewID(), identity.NewID()
	if _, err = f.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic image metadata fixture',clock_timestamp())`, fileID, f.wid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,'ready',$4,64,'{"kind":"image","contentType":"image/png","width":64,"height":64,"streams":1}','dev-media-v1',clock_timestamp())`, version, f.wid, fileID, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	character, err := f.service.assets.CreateCharacter(ctx, f.session, f.wid, assets.CharacterInput{Name: "原请求角色", ImageFileVersionID: version})
	if err != nil {
		t.Fatal(err)
	}
	var fileLicense assets.License
	for _, subject := range []struct{ kind, id string }{{"file", version}, {"character", character.ID}} {
		license, e := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: subject.kind, SubjectID: subject.id, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:frozen-input"})
		if e != nil {
			t.Fatal(e)
		}
		if subject.kind == "file" {
			fileLicense = license
		}
	}
	draft, err := f.creation.SaveInput(ctx, f.session, f.wid, "referenced-input", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "合成商品", Attachments: []creation.InputAttachment{}, Mentions: []creation.InputMention{{Kind: "character", ID: character.ID, VersionID: character.CurrentVersion.ID}}, Preferences: map[string]json.RawMessage{}}})
	if err != nil {
		t.Fatal(err)
	}
	admitted, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "referenced-request", LicenseRegion: "CN"})
	if err != nil {
		t.Fatal(err)
	}
	register := func(refs []assets.StoryboardReference) error {
		return f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			return f.service.assets.RegisterStoryboardDependencies(ctx, assetmerchant.New(tx, creationstore.Projects(tx, f.creation)), f.session, f.wid, f.project, "CN", refs, false)
		})
	}
	if err = register([]assets.StoryboardReference{{Kind: "character", ID: character.ID, VersionID: character.CurrentVersion.ID}}); err != nil {
		t.Fatal(err)
	}
	// This is the same replacement port used when the new saved board removes a role.
	if err = register(nil); err != nil {
		t.Fatal(err)
	}
	current, err := f.service.assets.GetProjectLicenses(ctx, f.session, f.wid, f.project)
	if err != nil || len(current.Requirements) != 0 {
		t.Fatal(current, err)
	}
	var intent creation.StageIntent
	if err = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var e error
		intent, e = f.creation.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: admitted.VideoTaskID, Stage: "production"})
		return e
	}); err != nil {
		t.Fatal(err)
	}
	actor, err := catalogtest.Admin(ctx, f.db, "frozen-license-price@example.test")
	if err != nil {
		t.Fatal(err)
	}
	tier, err := catalogtest.Publish(ctx, f.db, actor, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	if err != nil {
		t.Fatal(err)
	}
	f.service.billing = billingstore.NewService(f.transactions, f.now)
	quote := QuoteRequest{ID: "frozen-licensed-quote", WorkspaceID: f.wid, ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, TierID: tier.TierID, Quantity: "1"}
	if _, err = f.service.CreateQuote(ctx, f.session, quote); err != nil {
		t.Fatal(err)
	}
	if err = f.service.billing.Grant(ctx, f.session, f.wid, "frozen-test-grant", 100); err != nil {
		t.Fatal(err)
	}
	return f, quote, fileLicense
}
func TestConfirmationRechecksFrozenRequestAfterCurrentStoryboardRemovesReference(t *testing.T) {
	f, quote, fileLicense := frozenRequestLicenseFixture(t)
	ctx := context.Background()
	var err error
	if err = f.service.assets.RevokeLicense(ctx, f.session, f.wid, fileLicense.ID); err != nil {
		t.Fatal(err)
	}
	var blocked *assets.LicenseBlockedError
	if err = f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, "frozen-confirm"); !errors.As(err, &blocked) {
		t.Fatal("current empty projection incorrectly authorized the frozen referenced request", err)
	}
	var runs, reserved int
	if err = f.db.QueryRow(`SELECT count(*) FROM workflow_runs`).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if err = f.db.QueryRow(`SELECT reserved FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if runs != 0 || reserved != 0 {
		t.Fatal("license rejection left execution or money facts", runs, reserved)
	}
	current, err := f.service.assets.GetProjectLicenses(ctx, f.session, f.wid, f.project)
	if err != nil || len(current.Requirements) != 0 {
		t.Fatal("read-only check rewrote the current projection", current, err)
	}
}

func TestExecutionInputChecksFrozenReferenceWithoutRestoringCurrentProjection(t *testing.T) {
	f, quote, license := frozenRequestLicenseFixture(t)
	ctx := context.Background()
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, "frozen-worker-confirm"); err != nil {
		t.Fatal(err)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	job, found, err := backend.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	input, err := backend.Load(ctx, job)
	if err != nil || input.Request.LicenseRegion == nil || *input.Request.LicenseRegion != "CN" {
		t.Fatal(input, err)
	}
	if err = f.service.assets.RevokeLicense(ctx, f.session, f.wid, license.ID); err != nil {
		t.Fatal(err)
	}
	var blocked *assets.LicenseBlockedError
	input, err = backend.Load(ctx, job)
	if !errors.As(err, &blocked) || input.Request.Prompt != "" {
		t.Fatal("revoked frozen input was exposed for execution", input, err)
	}
	current, err := f.service.assets.GetProjectLicenses(ctx, f.session, f.wid, f.project)
	if err != nil || len(current.Requirements) != 0 {
		t.Fatal("execution policy changed the current projection", current, err)
	}
}

func TestLegacyReferencedInputNeedsRegionWhileUnreferencedInputRemainsReadable(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		empty := creation.InputContent{}
		if err := requireRequestReferenceLicenses(ctx, tx, f.creation, f.wid, empty, f.now()); err != nil {
			return err
		}
		legacy := creation.InputContent{Mentions: []creation.InputMention{{Kind: "character", ID: identity.NewID(), VersionID: identity.NewID()}}}
		if err := requireRequestReferenceLicenses(ctx, tx, f.creation, f.wid, legacy, f.now()); !errors.Is(err, creation.ErrRequestRegionRequired) {
			t.Fatal("legacy referenced source inferred a region", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
