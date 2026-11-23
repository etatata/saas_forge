package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"errors"
	"strings"
	"testing"
)

func TestNewRequestRequiresExplicitLicenseRegion(t *testing.T) {
	f := admissionFixtureFor(t)
	draft := f.save(t, "explicit-region", "合成商品", "0")
	_, err := f.service.SubmitInput(context.Background(), f.session, f.wid, creation.AdmissionInput{ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "no-region"})
	if !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("new request without explicit promotion region was accepted: %v", err)
	}
	var requests int
	if err = f.db.QueryRow(`SELECT count(*) FROM creation_requests`).Scan(&requests); err != nil || requests != 0 {
		t.Fatal("missing region created a request", requests, err)
	}
}

func TestSendingFreezesLicenseRegionAndRejectsSameKeyDrift(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "chosen-region", "合成商品", "0")
	input := creation.AdmissionInput{ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "chosen-region", LicenseRegion: "GB"}
	sent, err := f.service.SubmitInput(ctx, f.session, f.wid, input)
	if err != nil || sent.LicenseRegion == nil || *sent.LicenseRegion != "GB" {
		t.Fatal(sent, err)
	}
	again, err := f.service.SubmitInput(ctx, f.session, f.wid, input)
	if err != nil || again.RequestID != sent.RequestID || again.LicenseRegion == nil || *again.LicenseRegion != "GB" {
		t.Fatal("original receipt did not restore region", again, err)
	}
	input.LicenseRegion = "CN"
	if _, err = f.service.SubmitInput(ctx, f.session, f.wid, input); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("same-key region drift accepted", err)
	}
	if err = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		original, e := f.creation.RequestInputTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, sent.RequestID)
		if e == nil && (original.LicenseRegion == nil || *original.LicenseRegion != "GB") {
			t.Fatal("frozen region overwritten", original)
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
	originalDraft, err := f.creation.GetInput(ctx, f.session, f.wid, draft.ID)
	if err != nil || originalDraft.Content.LicenseRegion != nil {
		t.Fatal("sending changed the editable draft", originalDraft, err)
	}
	for _, region := range []string{"cn", "C", "CNY", " CN"} {
		input.Key = "invalid-region-" + strings.TrimSpace(region)
		input.LicenseRegion = region
		if _, err = f.service.SubmitInput(ctx, f.session, f.wid, input); !errors.Is(err, identity.ErrInvalid) {
			t.Fatalf("invalid region %q: %v", region, err)
		}
	}
	content := *draft.Content
	content.LicenseRegion = sent.LicenseRegion
	if _, err = f.creation.SaveInput(ctx, f.session, f.wid, draft.ID, creation.InputWrite{ExpectedRevision: draft.Revision, Mode: draft.Mode, Content: content}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("draft write accepted server-only request region", err)
	}
}
