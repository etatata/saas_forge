package assets

import (
	"context"
	"dianying.local/backend/internal/identity"
	"testing"
)

func TestProfileSnapshotKeepsOldVersionUntilExplicitAdoption(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	profile, err := f.s.CreateProfile(ctx, f.session, f.wid, "product", "测试商品")
	if err != nil {
		t.Fatal(err)
	}
	v1, err := f.s.CreateProfileVersion(ctx, f.session, f.wid, profile.ID, []byte(`{"name":"测试商品","price":"10","currency":"CNY"}`))
	if err != nil {
		t.Fatal(err)
	}
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "测试项目", "project-one")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := f.s.SnapshotProfile(ctx, f.session, f.wid, project.ID, profile.ID, v1.ID)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := f.s.CreateProfileVersion(ctx, f.session, f.wid, profile.ID, []byte(`{"name":"测试商品","price":"12","currency":"CNY"}`))
	if err != nil {
		t.Fatal(err)
	}
	old, err := f.s.GetSnapshot(ctx, f.session, f.wid, snapshot.ID)
	if err != nil || old.ProfileVersionID != v1.ID {
		t.Fatalf("old snapshot changed after profile update: %#v %v", old, err)
	}
	adopted, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: profile.ID, ProfileVersionID: v2.ID, ExpectedProjectRevision: snapshot.ProjectRevision, PreviousSnapshotID: snapshot.ID, ConfirmChanges: true})
	if err != nil || adopted.ProfileVersionID != v2.ID {
		t.Fatalf("explicit adoption did not create new snapshot: %#v %v", adopted, err)
	}
	if _, err := f.s.CreateProfile(ctx, f.session, f.wid, "unsupported", "bad"); err == nil || err != identity.ErrInvalid {
		t.Fatalf("unsupported profile kind accepted: %v", err)
	}
}
