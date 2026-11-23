package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"testing"
	"time"

	systemlibrarystore "dianying.local/backend/internal/assets/store/systemlibrary"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
)

func systemWAV() []byte {
	return append([]byte("RIFF"), bytes.Repeat([]byte{7}, 60)...)
}

func systemPNG(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Pix[0] = shade
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func systemLibrary(f uploadFixture) *SystemLibrary {
	return NewSystemLibrary(SystemLibraryConfig{Transactions: systemlibrarystore.Transactions(database.NewTxPort(f.db)), Store: f.s.store, Validator: fixtureValidator{}, Operator: "test:operator", Now: f.s.now})
}

func importSystem(t *testing.T, lib *SystemLibrary, name, kind string, scope SystemAssetScope) PlatformSystemAsset {
	t.Helper()
	raw, contentType := systemWAV(), "audio/wav"
	if kind == "image" {
		raw, contentType = systemPNG(t, uint8(len(name))), "image/png"
	}
	a, err := lib.Import(context.Background(), SystemAssetImport{Name: name, Kind: kind, ContentType: contentType, RightsBasis: "synthetic", EvidenceRef: "自制合成-" + name, Scope: scope}, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

var everyScope = SystemAssetScope{Browsable: true, Previewable: true, GenerationPurposes: []string{"marketing"}}

func auditCount(t *testing.T, f uploadFixture, action string) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT count(*) FROM identity_audit WHERE action=$1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSystemAssetImportValidatesRightsMediaAndAudits(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	lib := systemLibrary(f)
	valid := SystemAssetImport{Name: "轻快开场", Kind: "music", ContentType: "audio/wav", RightsBasis: "self_owned", EvidenceRef: "自制-001", Scope: everyScope}
	for _, mutate := range []func(*SystemAssetImport){
		func(in *SystemAssetImport) { in.RightsBasis = "licensed_external" },
		func(in *SystemAssetImport) { in.RightsBasis = "" },
		func(in *SystemAssetImport) { in.EvidenceRef = " " },
		func(in *SystemAssetImport) { in.Name = "" },
		func(in *SystemAssetImport) { in.Kind = "video" },
		func(in *SystemAssetImport) { in.ContentType = "image/png" },
		func(in *SystemAssetImport) { in.Scope.GenerationPurposes = []string{"advertising"} },
	} {
		in := valid
		mutate(&in)
		if _, err := lib.Import(ctx, in, bytes.NewReader(systemWAV())); !errors.Is(err, identity.ErrInvalid) {
			t.Fatalf("invalid import %+v accepted: %v", in, err)
		}
	}
	if _, err := systemLibrary(f).ForOperator(" ").Import(ctx, valid, bytes.NewReader(systemWAV())); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("import without operator reference: %v", err)
	}
	if _, err := lib.Import(ctx, valid, bytes.NewReader([]byte("not a wave file"))); !errors.Is(err, ErrMediaInvalid) {
		t.Fatalf("unvalidated media imported: %v", err)
	}
	if n := auditCount(t, f, "system_asset.import_rejected"); n != 1 {
		t.Fatalf("media rejection audits=%d", n)
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM system_assets`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejected media left a system asset: %d %v", count, err)
	}
	raw := systemWAV()
	sum := sha256.Sum256(raw)
	a, err := lib.Import(ctx, valid, bytes.NewReader(raw))
	if err != nil || a.Status != "active" || a.SHA256 != hex.EncodeToString(sum[:]) || a.ByteSize != int64(len(raw)) || a.Media.Kind != "audio" || a.RightsBasis != "self_owned" {
		t.Fatalf("import=%+v err=%v", a, err)
	}
	var actor string
	if err := f.db.QueryRow(`SELECT actor_ref FROM identity_audit WHERE action='system_asset.import' AND target_id=$1 AND workspace_id IS NULL`, a.ID).Scan(&actor); err != nil || actor != "test:operator" {
		t.Fatalf("import audit actor=%q err=%v", actor, err)
	}
	if _, err := f.db.Exec(`UPDATE system_asset_files SET byte_size=byte_size+1 WHERE id=$1`, a.FileID); err == nil {
		t.Fatal("system asset file version was rewritten")
	}
	if _, err := f.db.Exec(`UPDATE system_assets SET kind='image' WHERE id=$1`, a.ID); err == nil {
		t.Fatal("system asset identity was rewritten")
	}
	if _, err := f.db.Exec(`DELETE FROM system_assets WHERE id=$1`, a.ID); err == nil {
		t.Fatal("system asset was deleted")
	}
}

func TestSystemAssetVersionDraftAndPublish(t *testing.T) {
	f := fixture(t)
	lib := systemLibrary(f)
	a := importSystem(t, lib, "版本音乐", "music", everyScope)
	version, err := lib.CreateVersion(context.Background(), a.ID, SystemAssetVersionDraft{Name: "版本音乐二", Kind: "music", FileID: a.FileID, Scope: everyScope, License: map[string]any{"rightsBasis": "synthetic", "evidenceRef": "test", "purposes": []string{"marketing"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.PublishVersion(context.Background(), a.ID, version, "内容发布"); err != nil {
		t.Fatal(err)
	}
	updated, err := lib.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found *PlatformSystemAsset
	for i := range updated {
		if updated[i].ID == a.ID {
			found = &updated[i]
			break
		}
	}
	if found == nil || found.LatestVersion != 2 || found.PublishedVersionID == nil || *found.PublishedVersionID != version {
		t.Fatalf("published version=%+v", found)
	}
}

func TestSystemAssetsStayClosedUntilThePlatformSwitchOpens(t *testing.T) {
	t.Setenv("SYSTEM_ASSETS_ENABLED", "")
	f := fixture(t)
	ctx := context.Background()
	a := importSystem(t, systemLibrary(f), "轻快开场", "music", everyScope)
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "春季活动", "spring")
	if err != nil {
		t.Fatal(err)
	}
	page, err := f.s.ListSystemAssets(ctx, f.session, f.wid, "", "", "", 50)
	if err != nil || page.Open || len(page.Items) != 0 {
		t.Fatalf("closed list=%+v err=%v", page, err)
	}
	if _, _, err := f.s.SystemAssetPreview(ctx, f.session, f.wid, a.ID); !errors.Is(err, ErrSystemAssetsClosed) {
		t.Fatalf("closed preview: %v", err)
	}
	if _, _, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, a.ID, SystemAssetSelection{ProjectID: project.ID, Purpose: "marketing"}); !errors.Is(err, ErrSystemAssetsClosed) {
		t.Fatalf("closed selection: %v", err)
	}
	t.Setenv("SYSTEM_ASSETS_ENABLED", "yes")
	if page, _ := f.s.ListSystemAssets(ctx, f.session, f.wid, "", "", "", 50); page.Open {
		t.Fatal("a value other than true opened system assets")
	}
	t.Setenv("SYSTEM_ASSETS_ENABLED", "true")
	page, err = f.s.ListSystemAssets(ctx, f.session, f.wid, "", "", "", 50)
	if err != nil || !page.Open || len(page.Items) != 1 || page.Items[0].ID != a.ID {
		t.Fatalf("open list=%+v err=%v", page, err)
	}
}

func TestSystemAssetScopesAreCheckedIndependently(t *testing.T) {
	t.Setenv("SYSTEM_ASSETS_ENABLED", "true")
	f := fixture(t)
	ctx := context.Background()
	lib := systemLibrary(f)
	previewOnly := importSystem(t, lib, "咖啡馆氛围", "sound_effect", SystemAssetScope{Browsable: true, Previewable: true})
	usableOnly := importSystem(t, lib, "暖调窗景", "image", SystemAssetScope{Browsable: true, GenerationPurposes: []string{"marketing"}})
	hidden := importSystem(t, lib, "隐藏音乐", "music", SystemAssetScope{Previewable: true, GenerationPurposes: []string{"marketing"}})
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "春季活动", "spring")
	if err != nil {
		t.Fatal(err)
	}
	page, err := f.s.ListSystemAssets(ctx, f.session, f.wid, "", "", "", 50)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("browsable list=%+v err=%v", page, err)
	}
	for _, item := range page.Items {
		if item.ID == hidden.ID {
			t.Fatal("non-browsable asset listed")
		}
	}
	if page, _ := f.s.ListSystemAssets(ctx, f.session, f.wid, "image", "", "", 50); len(page.Items) != 1 || page.Items[0].ID != usableOnly.ID {
		t.Fatalf("kind filter=%+v", page)
	}
	if page, _ := f.s.ListSystemAssets(ctx, f.session, f.wid, "", "咖啡", "", 50); len(page.Items) != 1 || page.Items[0].ID != previewOnly.ID {
		t.Fatalf("name search=%+v", page)
	}
	if _, err := f.s.ListSystemAssets(ctx, f.session, f.wid, "video", "", "", 50); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("unknown kind filter: %v", err)
	}
	raw, mime, err := f.s.SystemAssetPreview(ctx, f.session, f.wid, previewOnly.ID)
	if err != nil || mime != "audio/wav" || !bytes.Equal(raw, systemWAV()) {
		t.Fatalf("preview mime=%q err=%v", mime, err)
	}
	if _, _, err := f.s.SystemAssetPreview(ctx, f.session, f.wid, usableOnly.ID); !errors.Is(err, ErrSystemAssetNotPreviewable) {
		t.Fatalf("preview without preview scope: %v", err)
	}
	selection := SystemAssetSelection{ProjectID: project.ID, Purpose: "marketing"}
	if _, _, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, previewOnly.ID, selection); !errors.Is(err, ErrSystemAssetNotUsable) {
		t.Fatalf("public preview granted original use: %v", err)
	}
	if _, _, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, usableOnly.ID, SystemAssetSelection{ProjectID: project.ID, Purpose: "advertising"}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("selection for an unsupported purpose: %v", err)
	}
	if _, _, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, usableOnly.ID, SystemAssetSelection{ProjectID: identity.NewID(), Purpose: "marketing"}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("selection into a missing project: %v", err)
	}
	ref, created, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, usableOnly.ID, selection)
	if err != nil || !created || ref.FileID != usableOnly.FileID || ref.Purpose != "marketing" || ref.SelectedBy != f.session.UserID {
		t.Fatalf("selection=%+v created=%v err=%v", ref, created, err)
	}
	f.clock.Add(60)
	again, created, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, usableOnly.ID, selection)
	if err != nil || created || !again.SelectedAt.Equal(ref.SelectedAt) {
		t.Fatalf("repeated selection=%+v created=%v err=%v", again, created, err)
	}
	if n := auditCount(t, f, "project.system_asset.select"); n != 1 {
		t.Fatalf("selection audits=%d", n)
	}
	if _, err := lib.UpdateScope(ctx, previewOnly.ID, SystemAssetScope{Browsable: true, Previewable: true, GenerationPurposes: []string{"marketing"}}); err != nil {
		t.Fatal(err)
	}
	if n := auditCount(t, f, "system_asset.scope_update"); n != 1 {
		t.Fatalf("scope audits=%d", n)
	}
	if _, created, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, previewOnly.ID, selection); err != nil || !created {
		t.Fatalf("selection after granting generation use: %v", err)
	}
	if _, err := lib.UpdateScope(ctx, previewOnly.ID, SystemAssetScope{Browsable: true}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.SystemAssetPreview(ctx, f.session, f.wid, previewOnly.ID); !errors.Is(err, ErrSystemAssetNotPreviewable) {
		t.Fatalf("preview after removing preview scope: %v", err)
	}
}

func TestArchivedSystemAssetKeepsReferencesButBlocksNewUseAndGeneration(t *testing.T) {
	t.Setenv("SYSTEM_ASSETS_ENABLED", "true")
	f := fixture(t)
	ctx := context.Background()
	lib := systemLibrary(f)
	now := licenseNow(f)
	opening := importSystem(t, lib, "轻快开场", "music", everyScope)
	alternative := importSystem(t, lib, "柔和转场", "music", everyScope)
	image := importSystem(t, lib, "暖调窗景", "image", everyScope)
	hiddenMusic := importSystem(t, lib, "未开放音乐", "music", SystemAssetScope{GenerationPurposes: []string{"marketing"}})
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "春季活动", "spring")
	if err != nil {
		t.Fatal(err)
	}
	before, err := f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	selection := SystemAssetSelection{ProjectID: project.ID, Purpose: "marketing"}
	if _, _, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, opening.ID, selection); err != nil {
		t.Fatal(err)
	}
	status, err := f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil || status.RequirementsDigest == before.RequirementsDigest {
		t.Fatalf("system asset reference did not join the dependency digest: %+v %v", status, err)
	}
	if err := gate(f, project.ID, now); !errors.Is(err, ErrLicenseCheckRequired) {
		t.Fatalf("submission with an unchecked system asset reference: %v", err)
	}
	check, err := f.s.RunProjectLicenseCheck(ctx, f.session, f.wid, project.ID, "0")
	if err != nil || !check.Passed || len(check.Items) != 1 || check.Items[0].SubjectType != "system_asset" || check.Items[0].Result != "valid" {
		t.Fatalf("check=%+v err=%v", check, err)
	}
	if _, err := f.s.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, project.ID, check.ID, "0"); err != nil {
		t.Fatal(err)
	}
	if err := gate(f, project.ID, now); err != nil {
		t.Fatalf("submission with a usable system asset: %v", err)
	}
	if _, err := lib.Archive(ctx, opening.ID, " "); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("archive without reason: %v", err)
	}
	archived, err := lib.Archive(ctx, opening.ID, "授权材料复核未通过")
	if err != nil || archived.Status != "archived" || archived.ArchivedAt == nil || archived.ArchiveReason == nil || archived.ArchivedBy == nil || *archived.ArchivedBy != "test:operator" {
		t.Fatalf("archived=%+v err=%v", archived, err)
	}
	if _, err := lib.Archive(ctx, opening.ID, "重复下架"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("repeated archive: %v", err)
	}
	if _, err := lib.UpdateScope(ctx, opening.ID, everyScope); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("scope change after archive: %v", err)
	}
	if n := auditCount(t, f, "system_asset.archive"); n != 1 {
		t.Fatalf("archive audits=%d", n)
	}
	page, err := f.s.ListSystemAssets(ctx, f.session, f.wid, "music", "", "", 50)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != alternative.ID {
		t.Fatalf("archived asset still listed: %+v %v", page, err)
	}
	if _, _, err := f.s.SystemAssetPreview(ctx, f.session, f.wid, opening.ID); !errors.Is(err, ErrSystemAssetArchived) {
		t.Fatalf("old preview address after archive: %v", err)
	}
	if _, _, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, opening.ID, selection); !errors.Is(err, ErrSystemAssetArchived) {
		t.Fatalf("repeat selection after archive: %v", err)
	}
	other, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "周末活动", "weekend")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, opening.ID, SystemAssetSelection{ProjectID: other.ID, Purpose: "marketing"}); !errors.Is(err, ErrSystemAssetArchived) {
		t.Fatalf("new selection after archive: %v", err)
	}
	refs, err := f.s.ListProjectSystemAssets(ctx, f.session, f.wid, project.ID)
	if err != nil || len(refs.Items) != 1 {
		t.Fatalf("project references=%+v err=%v", refs, err)
	}
	ref := refs.Items[0]
	if ref.AssetID != opening.ID || ref.FileID != opening.FileID || ref.State != "archived" || len(ref.Alternatives) != 1 || ref.Alternatives[0].ID != alternative.ID {
		t.Fatalf("affected reference=%+v", ref)
	}
	for _, alt := range ref.Alternatives {
		if alt.ID == image.ID || alt.ID == hiddenMusic.ID {
			t.Fatalf("alternative of another kind or not browsable: %+v", alt)
		}
	}
	var blocked *LicenseBlockedError
	if err := gate(f, project.ID, now); !errors.As(err, &blocked) || blocked.Items[0].Result != "archived" {
		t.Fatalf("submission with an archived system asset: %v", err)
	}
	if _, err := f.db.Exec(`DELETE FROM project_system_asset_refs WHERE project_id=$1`, project.ID); err == nil {
		t.Fatal("system asset reference was deleted")
	}
	if _, err := f.db.Exec(`UPDATE system_assets SET status='active',archived_at=NULL,archive_reason=NULL,archived_by=NULL WHERE id=$1`, opening.ID); err == nil {
		t.Fatal("archived system asset was reactivated")
	}

	if _, _, err := f.s.SelectSystemAsset(ctx, f.session, f.wid, alternative.ID, SystemAssetSelection{ProjectID: other.ID, Purpose: "marketing"}); err != nil {
		t.Fatal(err)
	}
	recheck, err := f.s.RunProjectLicenseCheck(ctx, f.session, f.wid, other.ID, "0")
	if err != nil || !recheck.Passed {
		t.Fatalf("recheck=%+v err=%v", recheck, err)
	}
	if _, err := f.s.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, other.ID, recheck.ID, "0"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SYSTEM_ASSETS_ENABLED", "false")
	if err := gate(f, other.ID, now); !errors.As(err, &blocked) || blocked.Items[0].Result != "closed" {
		t.Fatalf("retry while system assets are closed: %v", err)
	}
	if refs, err := f.s.ListProjectSystemAssets(ctx, f.session, f.wid, other.ID); err != nil || refs.Open || refs.Items[0].State != "closed" || len(refs.Items[0].Alternatives) != 0 {
		t.Fatalf("closed project references=%+v err=%v", refs, err)
	}
	t.Setenv("SYSTEM_ASSETS_ENABLED", "true")
	if _, err := lib.UpdateScope(ctx, alternative.ID, SystemAssetScope{Browsable: true, Previewable: true}); err != nil {
		t.Fatal(err)
	}
	if err := gate(f, other.ID, now.Add(time.Minute)); !errors.As(err, &blocked) || blocked.Items[0].Result != "not_usable" {
		t.Fatalf("retry after generation use was withdrawn: %v", err)
	}
}
