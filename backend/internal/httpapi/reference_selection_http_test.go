package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/identity"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/url"
	"reflect"
	"testing"
	"time"
)

func referenceImage(t *testing.T, f marketingConfirmationHTTPFixture, name string) assets.Upload {
	t.Helper()
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 32, 32)))
	hash := sha256.Sum256(b.Bytes())
	ctx := context.Background()
	up, err := f.options.Assets.Create(ctx, f.session, f.workspace.ID, assets.Input{Name: name, ContentType: "image/png", ByteSize: int64(b.Len()), SHA256: hex.EncodeToString(hash[:]), RightsBasis: "synthetic"}, identity.NewID())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.options.Assets.Put(ctx, f.session, f.workspace.ID, up.ID, bytes.NewReader(b.Bytes())); err != nil {
		t.Fatal(err)
	}
	up, err = f.options.Assets.Complete(ctx, f.session, f.workspace.ID, up.ID)
	if err != nil || up.State != "ready" {
		t.Fatal(up, err)
	}
	return up
}
func selectionFacts(t *testing.T, f marketingConfirmationHTTPFixture) []int {
	t.Helper()
	out := make([]int, 7)
	if err := f.h.db.QueryRow(`SELECT (SELECT count(*) FROM asset_project_snapshots),(SELECT count(*) FROM creation_requests),(SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM billing_units),(SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM workflow_runs),(SELECT count(*) FROM ai_attempts)`).Scan(&out[0], &out[1], &out[2], &out[3], &out[4], &out[5], &out[6]); err != nil {
		t.Fatal(err)
	}
	return out
}
func TestReferenceSelectionHTTPRechecksExactUseLicenseAndNeverAdoptsOrCharges(t *testing.T) {
	f := preferenceHTTPFixture(t)
	ctx := context.Background()
	up := referenceImage(t, f, "合成咖啡首帧.png")
	call := func(kind, id, version, purpose, wid string) (int, assets.ReferenceSelectionCheck) {
		q := url.Values{"kind": {kind}, "id": {id}, "versionId": {version}, "purpose": {purpose}, "region": {"CN"}}
		got := f.h.call(identity.Merchant, "GET", "/api/v1/workspaces/"+wid+"/reference-selection-check?"+q.Encode(), f.token, nil)
		var view assets.ReferenceSelectionCheck
		_ = json.Unmarshal(got.Body.Bytes(), &view)
		if got.Code == 200 && got.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("private check cacheable")
		}
		return got.Code, view
	}
	now := time.Now().UTC()
	if _, err := f.options.Assets.CreateLicense(ctx, f.session, f.workspace.ID, assets.LicenseInput{SubjectType: "file", SubjectID: up.VersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-file-license"}); err != nil {
		t.Fatal(err)
	}

	character, err := f.options.Assets.CreateCharacter(ctx, f.session, f.workspace.ID, assets.CharacterInput{Name: "精确版本角色", ImageFileVersionID: up.VersionID}, "reference-character")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.options.Assets.CreateLicense(ctx, f.session, f.workspace.ID, assets.LicenseInput{SubjectType: "character", SubjectID: character.ID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-character-license"}); err != nil {
		t.Fatal(err)
	}
	if code, view := call("character", character.ID, character.CurrentVersion.ID, "facts", f.workspace.ID); code != 200 || !view.Available || view.VersionID != character.CurrentVersion.ID {
		t.Fatal("licensed exact character query lost through application store assembly", code, view)
	}
	before := selectionFacts(t, f)
	code, view := call("file", up.ID, up.VersionID, "first_frame", f.workspace.ID)
	if code != 200 || !view.Available || view.Name != up.Name {
		t.Fatal("ready current use rejected", code, view)
	}
	_, view = call("file", up.ID, identity.NewID(), "first_frame", f.workspace.ID)
	if view.Available {
		t.Fatal("exact version replaced")
	}
	_, view = call("file", up.ID, up.VersionID, "visual_reference", f.workspace.ID)
	if view.Available || view.Reason == "" {
		t.Fatal("unsupported reference admitted")
	}
	if code, _ = call("file", up.ID, up.VersionID, "first_frame", identity.NewID()); code != 404 && code != 403 {
		t.Fatal("foreign workspace admitted", code)
	}
	// This tests current licensing without mutating an immutable upload or file.
	license, err := f.options.Assets.CreateLicense(ctx, f.session, f.workspace.ID, assets.LicenseInput{SubjectType: "file", SubjectID: up.VersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "US", StartsAt: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-only"})
	if err != nil {
		t.Fatal(err)
	}
	if err = f.options.Assets.RevokeLicense(ctx, f.session, f.workspace.ID, license.ID); err != nil {
		t.Fatal(err)
	}
	// Revoke matching file licences through the public service; technical readiness never granted one.
	licenses, err := f.options.Assets.ListLicenses(ctx, f.session, f.workspace.ID, "file", up.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range licenses {
		if l.Status != "revoked" {
			if err = f.options.Assets.RevokeLicense(ctx, f.session, f.workspace.ID, l.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, view = call("file", up.ID, up.VersionID, "first_frame", f.workspace.ID)
	if view.Available || view.Reason == "" {
		t.Fatal("revoked use admitted", view)
	}
	after := selectionFacts(t, f)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("read checks changed project/task/financial state", before, after)
	}
}

func TestReferenceSelectionHTTPFactsKeepProfileAndProjectSnapshotsSeparate(t *testing.T) {
	f := preferenceHTTPFixture(t)
	ctx := context.Background()
	s := f.options.Assets
	p, err := s.CreateProfile(ctx, f.session, f.workspace.ID, "product", "合成商品")
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.CreateProfileVersion(ctx, f.session, f.workspace.ID, p.ID, []byte(`{"name":"原合成商品","price":"10","currency":"CNY"}`))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.SnapshotProfile(ctx, f.session, f.workspace.ID, f.project, p.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateProfileVersion(ctx, f.session, f.workspace.ID, p.ID, []byte(`{"name":"新版合成商品","price":"20","currency":"CNY"}`))
	if err != nil {
		t.Fatal(err)
	}
	before := selectionFacts(t, f)
	query := url.Values{"kind": {"product"}, "id": {p.ID}, "versionId": {first.ID}, "purpose": {"facts"}, "region": {"CN"}}
	got := f.h.call(identity.Merchant, "GET", "/api/v1/workspaces/"+f.workspace.ID+"/reference-selection-check?"+query.Encode(), f.token, nil)
	var view assets.ReferenceSelectionCheck
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &view) != nil || !view.Available || view.VersionID != first.ID || view.Name != "原合成商品" {
		t.Fatal("old candidate was renamed or replaced", got.Code, view)
	}
	old, err := s.GetSnapshot(ctx, f.session, f.workspace.ID, snapshot.ID)
	if err != nil || old.ProfileVersionID != first.ID {
		t.Fatal("candidate read adopted current version", old, err)
	}
	if after := selectionFacts(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("candidate read wrote project or financial facts", before, after)
	}
}
