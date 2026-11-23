package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"dianying.local/backend/internal/identity"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/assets/store/merchant"
)

func profileReadyImage(t *testing.T, f uploadFixture, wid, key string, shade uint8) Upload {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24, 16))
	img.SetRGBA(0, 0, color.RGBA{R: shade, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(b.Bytes())
	ctx := context.Background()
	u, err := f.s.Create(ctx, f.session, wid, Input{Name: key + ".png", ContentType: "image/png", ByteSize: int64(b.Len()), SHA256: hex.EncodeToString(hash[:]), RightsBasis: "synthetic"}, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.Put(ctx, f.session, wid, u.ID, bytes.NewReader(b.Bytes())); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.Complete(ctx, f.session, wid, u.ID); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestWorkProductFactsReadTheProductionRevisionAndIgnoreLaterSelections(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "活动", "promotion")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := f.s.CreateProfile(ctx, f.session, f.wid, "product", "咖啡")
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.s.CreateProfileVersion(ctx, f.session, f.wid, profile.ID, []byte(`{"price":"10","currency":"CNY","salesStatus":"在售","promotionEndsAt":"2026-11-22T00:00:00Z"}`))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := f.s.SnapshotProfile(ctx, f.session, f.wid, project.ID, profile.ID, first.ID)
	if err != nil || snapshot.ProjectRevision != "1" {
		t.Fatalf("initial adoption: %+v, %v", snapshot, err)
	}
	latest, err := f.s.SaveProfileVersion(ctx, f.session, f.wid, profile.ID, ProfileVersionInput{ExpectedRevision: "1", Data: json.RawMessage(`{"name":"咖啡","price":"12","currency":"CNY","salesStatus":"停售"}`), Files: []ProfileFile{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.AdoptProfileVersion(ctx, f.session, f.wid, ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: profile.ID, ProfileVersionID: latest.ID, ExpectedProjectRevision: "1", PreviousSnapshotID: snapshot.ID, ConfirmChanges: true}); err != nil {
		t.Fatal(err)
	}
	other, err := f.s.CreateProfile(ctx, f.session, f.wid, "product", "茶")
	if err != nil {
		t.Fatal(err)
	}
	otherVersion, err := f.s.CreateProfileVersion(ctx, f.session, f.wid, other.ID, []byte(`{"salesStatus":"停售"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.SnapshotProfile(ctx, f.session, f.wid, project.ID, other.ID, otherVersion.ID); err != nil {
		t.Fatal(err)
	}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	pairs, err := merchant.New(tx, nil).LockWorkProductFacts(ctx, f.wid, project.ID, 1)
	if err != nil || len(pairs) != 1 || pairs[0].SnapshotID != snapshot.ID || pairs[0].CurrentVersionID != latest.ID {
		t.Fatalf("work facts resolved against the wrong production revision: %+v, %v", pairs, err)
	}
	changes, err := CompareWorkProductFacts(pairs, time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC))
	if err != nil || len(changes) != 1 {
		t.Fatalf("work comparison: %+v, %v", changes, err)
	}
	got := changes[0]
	if got.ProfileID != profile.ID || got.Name != "咖啡" || !got.PromotionExpired || got.Before.Price != "10" || got.Current.Price != "12" || got.Before.SalesStatus != "在售" || got.Current.SalesStatus != "停售" {
		t.Fatalf("work comparison lost frozen or current facts: %+v", got)
	}
}
func TestProfileAdoptionFreezesActualFilesAndRequiresExplicitCurrentConfirmation(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	first := profileReadyImage(t, f, f.wid, "image-one", 10)
	second := profileReadyImage(t, f, f.wid, "image-two", 80)
	p, err := f.s.CreateProfile(ctx, f.session, f.wid, "product", "咖啡")
	if err != nil {
		t.Fatal(err)
	}
	v1, err := f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, ProfileVersionInput{ExpectedRevision: "0", Data: json.RawMessage(`{"name":"咖啡","price":"10.00","currency":"CNY","promotionEndsAt":"2026-11-21T21:00:00+08:00"}`), Files: []ProfileFile{{Role: "image", FileVersionID: first.VersionID}}})
	if err != nil {
		t.Fatal(err)
	}
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "春季活动", "spring")
	if err != nil {
		t.Fatal(err)
	}
	original, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: p.ID, ProfileVersionID: v1.ID, ExpectedProjectRevision: "0", ConfirmChanges: true})
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "另一个项目", "other")
	if err != nil {
		t.Fatal(err)
	}
	otherSnap, err := f.s.SnapshotProfile(ctx, f.session, f.wid, other.ID, p.ID, v1.ID)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, ProfileVersionInput{ExpectedRevision: "1", Data: json.RawMessage(`{"name":"咖啡","price":"12.00","currency":"CNY"}`), Files: []ProfileFile{{Role: "image", FileVersionID: second.VersionID}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, ProfileVersionInput{ExpectedRevision: "1", Data: v2.Data, Files: v2.Files}); err != identity.ErrConflict {
		t.Fatalf("stale profile edit accepted: %v", err)
	}
	preview, err := f.s.PreviewProfileAdoption(ctx, f.session, f.wid, project.ID, p.ID, v2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.FilesChanged || len(preview.Fields) != 2 || preview.Fields[0].Field != "price" || string(preview.Fields[0].Before) != `"10.00"` || string(preview.Fields[0].After) != `"12.00"` || preview.Fields[1].Field != "promotionEndsAt" || string(preview.Fields[1].Before) != `"2026-11-21T13:00:00Z"` || len(preview.Fields[1].After) != 0 {
		t.Fatalf("incorrect comparison: %#v", preview)
	}
	in := ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: p.ID, ProfileVersionID: v2.ID, ExpectedProjectRevision: preview.ProjectRevision, PreviousSnapshotID: preview.PreviousSnapshotID}
	if _, err = f.s.AdoptProfileVersion(ctx, f.session, f.wid, in); err != identity.ErrInvalid {
		t.Fatalf("unconfirmed replacement accepted: %v", err)
	}
	in.ConfirmChanges = true
	in.ExpectedProjectRevision = "0"
	if _, err = f.s.AdoptProfileVersion(ctx, f.session, f.wid, in); err != identity.ErrConflict {
		t.Fatalf("stale project revision accepted: %v", err)
	}
	in.ExpectedProjectRevision = preview.ProjectRevision
	adopted, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, in)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, in)
	if err != nil || replay.ID != adopted.ID {
		t.Fatalf("adoption retry changed snapshot: %#v %v", replay, err)
	}
	for _, id := range []string{original.ID, otherSnap.ID} {
		snap, err := f.s.GetSnapshot(ctx, f.session, f.wid, id)
		if err != nil || !sameProfileJSON(snap.Data, v1.Data) || len(snap.Files) != 1 || snap.Files[0].FileVersionID != first.VersionID {
			t.Fatalf("old facts or files changed: %#v %v", snap, err)
		}
	}
	current, err := f.s.GetProfileProject(ctx, f.session, f.wid, project.ID)
	if err != nil || current.Revision != "2" || current.ConfirmationRequired || len(current.RequiredConfirmations) != 0 || len(current.Selections) != 1 || current.Selections[0].ID != adopted.ID {
		t.Fatalf("project without downstream confirmations reported stale: %#v %v", current, err)
	}
	if _, err = f.s.AdoptProfileVersion(ctx, f.session, f.wid, ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: p.ID, ProfileVersionID: v2.ID, ExpectedProjectRevision: "2", PreviousSnapshotID: adopted.ID, ConfirmChanges: true}); err != identity.ErrConflict {
		t.Fatalf("re-adopting the selected version advanced the project: %v", err)
	}
	raw, mime, err := f.s.ProfileFilePreview(ctx, f.session, f.wid, p.ID, v1.ID, first.VersionID)
	if err != nil || mime != "image/png" || len(raw) == 0 {
		t.Fatalf("old image no longer readable: %v", err)
	}
	if _, _, err = f.s.ProfileFilePreview(ctx, f.session, f.wid, p.ID, v1.ID, second.VersionID); err != identity.ErrNotFound {
		t.Fatalf("unbound version previewed: %v", err)
	}
	if _, err = f.db.Exec("UPDATE asset_profile_versions SET data='{}' WHERE id=$1", v1.ID); err == nil {
		t.Fatal("historical fields mutated")
	}
	if _, err = f.db.Exec("DELETE FROM asset_project_snapshots WHERE id=$1", original.ID); err == nil {
		t.Fatal("historical snapshot deleted")
	}
	if _, err = f.db.Exec("INSERT INTO asset_profile_files(workspace_id,profile_version_id,file_version_id,role,position) VALUES($1,$2,$3,'image',1)", f.wid, v1.ID, second.VersionID); err == nil {
		t.Fatal("historical version gained a new file")
	}
}
func TestProfileFilesRejectReadyImageFromAnotherWorkspace(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	other := identity.NewID()
	if _, err := f.db.Exec("INSERT INTO workspaces(id,name) VALUES($1,'另一空间')", other); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'owner')", other, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	image := profileReadyImage(t, f, other, "foreign-image", 200)
	p, err := f.s.CreateProfile(ctx, f.session, f.wid, "brand", "品牌")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, ProfileVersionInput{ExpectedRevision: "0", Data: json.RawMessage(`{"name":"品牌"}`), Files: []ProfileFile{{Role: "logo", FileVersionID: image.VersionID}}}); err != identity.ErrConflict {
		t.Fatalf("cross-workspace image accepted: %v", err)
	}
}

func sameProfileJSON(a, b []byte) bool {
	var x, y any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	return reflect.DeepEqual(x, y)
}

func TestProfileAdoptionRejectsUnconfirmedFirstSelectionAndInvalidatesOldStoryboard(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	p, _ := f.s.CreateProfile(ctx, f.session, f.wid, "store", "门店")
	v, _ := f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, ProfileVersionInput{ExpectedRevision: "0", Data: json.RawMessage(`{"name":"门店"}`), Files: []ProfileFile{}})
	project, _ := f.s.CreateProfileProject(ctx, f.session, f.wid, "活动", "project")
	in := ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: p.ID, ProfileVersionID: v.ID, ExpectedProjectRevision: "0"}
	if _, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, in); err != identity.ErrInvalid {
		t.Fatalf("unconfirmed first adoption: %v", err)
	}
	board, err := f.creation.SaveStoryboard(ctx, f.session, f.wid, project.ID, []byte(`{"shots":[]}`), 0)
	if err != nil {
		t.Fatal(err)
	}
	in.ConfirmChanges = true
	if _, err = f.s.AdoptProfileVersion(ctx, f.session, f.wid, in); err != nil {
		t.Fatal(err)
	}
	if err = f.creation.ConfirmStoryboard(ctx, f.session, f.wid, board.ID); err != identity.ErrConflict {
		t.Fatalf("confirmed storyboard from old project revision: %v", err)
	}
	current, err := f.s.GetProfileProject(ctx, f.session, f.wid, project.ID)
	if err != nil || !current.ConfirmationRequired || !reflect.DeepEqual(current.RequiredConfirmations, []string{"storyboard"}) {
		t.Fatalf("stale storyboard not reported: %#v %v", current, err)
	}
	board, err = f.creation.SaveStoryboard(ctx, f.session, f.wid, project.ID, []byte(`{"shots":[1]}`), board.Revision)
	if err != nil {
		t.Fatalf("storyboard cannot follow the new project revision: %v", err)
	}
	if err = f.creation.ConfirmStoryboard(ctx, f.session, f.wid, board.ID); err != nil {
		t.Fatalf("storyboard cannot be confirmed for the new project revision: %v", err)
	}
	current, err = f.s.GetProfileProject(ctx, f.session, f.wid, project.ID)
	if err != nil || current.ConfirmationRequired || len(current.RequiredConfirmations) != 0 {
		t.Fatalf("reconfirmed storyboard still reported stale: %#v %v", current, err)
	}
}

func TestConfirmedStoryboardBecomesEditableOnlyAfterProfileAdoption(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	p, _ := f.s.CreateProfile(ctx, f.session, f.wid, "product", "咖啡")
	v1, _ := f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, ProfileVersionInput{ExpectedRevision: "0", Data: json.RawMessage(`{"name":"咖啡","price":"10","currency":"CNY"}`), Files: []ProfileFile{}})
	project, _ := f.s.CreateProfileProject(ctx, f.session, f.wid, "活动", "project")
	first, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: p.ID, ProfileVersionID: v1.ID, ExpectedProjectRevision: "0", ConfirmChanges: true})
	if err != nil {
		t.Fatal(err)
	}
	board, err := f.creation.SaveStoryboard(ctx, f.session, f.wid, project.ID, []byte(`{"price":"10"}`), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.creation.ConfirmStoryboard(ctx, f.session, f.wid, board.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.creation.SaveStoryboard(ctx, f.session, f.wid, project.ID, []byte(`{"price":"11"}`), board.Revision); err != identity.ErrConflict {
		t.Fatalf("storyboard confirmed for the current project revision was edited: %v", err)
	}
	preview, err := f.s.PreviewProfileAdoption(ctx, f.session, f.wid, project.ID, p.ID, v1.ID)
	if err != nil || !reflect.DeepEqual(preview.RequiredConfirmations, []string{"storyboard"}) {
		t.Fatalf("preview omitted the storyboard to reconfirm: %#v %v", preview, err)
	}
	v2, _ := f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, ProfileVersionInput{ExpectedRevision: "1", Data: json.RawMessage(`{"name":"咖啡","price":"12","currency":"CNY"}`), Files: []ProfileFile{}})
	if _, err = f.s.AdoptProfileVersion(ctx, f.session, f.wid, ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: p.ID, ProfileVersionID: v2.ID, ExpectedProjectRevision: "1", PreviousSnapshotID: first.ID, ConfirmChanges: true}); err != nil {
		t.Fatal(err)
	}
	if err = f.creation.ConfirmStoryboard(ctx, f.session, f.wid, board.ID); err != identity.ErrConflict {
		t.Fatalf("old confirmation reused for the new project revision: %v", err)
	}
	board, err = f.creation.SaveStoryboard(ctx, f.session, f.wid, project.ID, []byte(`{"price":"12"}`), board.Revision)
	if err != nil {
		t.Fatalf("stale confirmed storyboard could not be revised: %v", err)
	}
	if err = f.creation.ConfirmStoryboard(ctx, f.session, f.wid, board.ID); err != nil {
		t.Fatal(err)
	}
}

func TestProfileReferenceToMissingBrandIsInvalidInput(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	p, _ := f.s.CreateProfile(ctx, f.session, f.wid, "product", "咖啡")
	_, err := f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, ProfileVersionInput{ExpectedRevision: "0", Data: json.RawMessage(`{"name":"咖啡","brandId":"` + identity.NewID() + `"}`), Files: []ProfileFile{}})
	if err != identity.ErrInvalid {
		t.Fatalf("missing brand reference: %v", err)
	}
}
func TestProfileWriteReceiptsReplayExactRequestsAndRejectChangedPayload(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	p, err := f.s.CreateProfile(ctx, f.session, f.wid, "brand", "品牌", "create-key")
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.s.CreateProfile(ctx, f.session, f.wid, "brand", "品牌", "create-key")
	if err != nil || again.ID != p.ID {
		t.Fatalf("duplicate profile: %v", err)
	}
	if _, err = f.s.CreateProfile(ctx, f.session, f.wid, "brand", "另一个", "create-key"); err != identity.ErrConflict {
		t.Fatalf("changed create receipt: %v", err)
	}
	in := ProfileVersionInput{ExpectedRevision: "0", Data: json.RawMessage(`{"name":"品牌"}`), Files: []ProfileFile{}}
	v, err := f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, in, "version-key")
	if err != nil {
		t.Fatal(err)
	}
	againV, err := f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, in, "version-key")
	if err != nil || againV.ID != v.ID {
		t.Fatalf("duplicate version: %v", err)
	}
	in.Data = json.RawMessage(`{"name":"改名"}`)
	if _, err = f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, in, "version-key"); err != identity.ErrConflict {
		t.Fatalf("changed version receipt: %v", err)
	}
	project, _ := f.s.CreateProfileProject(ctx, f.session, f.wid, "活动", "project")
	adoption := ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: p.ID, ProfileVersionID: v.ID, ExpectedProjectRevision: "0", ConfirmChanges: true}
	snap, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, adoption, "adopt-key")
	if err != nil {
		t.Fatal(err)
	}
	againS, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, adoption, "adopt-key")
	if err != nil || snap.ID != againS.ID {
		t.Fatalf("duplicate snapshot: %v", err)
	}
	adoption.PreviousSnapshotID = snap.ID
	if _, err = f.s.AdoptProfileVersion(ctx, f.session, f.wid, adoption, "adopt-key"); err != identity.ErrConflict {
		t.Fatalf("changed adoption receipt: %v", err)
	}
	versions, err := f.s.ListProfileVersions(ctx, f.session, f.wid, p.ID, "", 1)
	if err != nil || len(versions.Items) != 1 {
		t.Fatalf("version history: %#v %v", versions, err)
	}
	history, err := f.s.ListProfileSnapshots(ctx, f.session, f.wid, project.ID, "", 1)
	if err != nil || len(history.Items) != 1 {
		t.Fatalf("snapshot history: %#v %v", history, err)
	}
}
