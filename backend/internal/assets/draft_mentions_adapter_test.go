package assets

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"dianying.local/backend/internal/assets/readmodel/mentions"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestDraftMentionAdapterPreservesExactVersionAndWorkspace(t *testing.T) {
	fixture := fixture(t)
	ctx := context.Background()
	profile, err := fixture.s.CreateProfile(ctx, fixture.session, fixture.wid, "product", "商品")
	if err != nil {
		t.Fatal(err)
	}
	first, err := fixture.s.SaveProfileVersion(ctx, fixture.session, fixture.wid, profile.ID, ProfileVersionInput{ExpectedRevision: "0", Data: json.RawMessage(`{"name":"旧版商品"}`), Files: []ProfileFile{}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := fixture.s.SaveProfileVersion(ctx, fixture.session, fixture.wid, profile.ID, ProfileVersionInput{ExpectedRevision: "1", Data: json.RawMessage(`{"name":"新版商品"}`), Files: []ProfileFile{}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := fixture.auth.WorkspaceService(fixture.session).CreateWorkspace(ctx, kernel.Actor{Domain: fixture.session.IdentityDomain, UserID: fixture.session.UserID}, "其他空间", "mention-other")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, workspace, kind, profile, version, expected string
		available                                         bool
	}{
		{name: "frozen old version", workspace: fixture.wid, kind: "product", profile: profile.ID, version: first.ID, expected: "旧版商品", available: true},
		{name: "explicit new version", workspace: fixture.wid, kind: "product", profile: profile.ID, version: second.ID, expected: "新版商品", available: true},
		{name: "foreign workspace", workspace: other.WorkspaceID, kind: "product", profile: profile.ID, version: first.ID},
		{name: "wrong kind", workspace: fixture.wid, kind: "brand", profile: profile.ID, version: first.ID},
		{name: "wrong owner", workspace: fixture.wid, kind: "product", profile: identity.NewID(), version: first.ID},
		{name: "unknown version", workspace: fixture.wid, kind: "product", profile: profile.ID, version: identity.NewID()},
		{name: "unknown character", workspace: fixture.wid, kind: "character", profile: identity.NewID(), version: identity.NewID()},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := fixture.transactions.WithWorkspaceTx(ctx, fixture.session, test.workspace, func(tx *sql.Tx) error {
				name, available, err := ResolveDraftMention(ctx, mentions.New(tx), test.workspace, test.kind, test.profile, test.version)
				if err != nil || available != test.available || name != test.expected {
					t.Fatalf("resolved mention: %q %v %v", name, available, err)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	image := profileReadyImage(t, fixture, fixture.wid, "character-mention", 32)
	character, err := fixture.s.CreateCharacter(ctx, fixture.session, fixture.wid, CharacterInput{Name: "旧角色", ImageFileVersionID: image.VersionID})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := fixture.s.UpdateCharacter(ctx, fixture.session, fixture.wid, character.ID, CharacterInput{ExpectedRevision: "1", Name: "新角色", ImageFileVersionID: image.VersionID})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, workspace, id, version, expected string
		available                              bool
	}{
		{name: "character old version", workspace: fixture.wid, id: character.ID, version: character.CurrentVersion.ID, expected: "旧角色", available: true},
		{name: "character new version", workspace: fixture.wid, id: character.ID, version: updated.CurrentVersion.ID, expected: "新角色", available: true},
		{name: "character wrong workspace", workspace: other.WorkspaceID, id: character.ID, version: character.CurrentVersion.ID},
		{name: "character wrong version", workspace: fixture.wid, id: character.ID, version: identity.NewID()},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := fixture.transactions.WithWorkspaceTx(ctx, fixture.session, test.workspace, func(tx *sql.Tx) error {
				name, available, err := ResolveDraftMention(ctx, mentions.New(tx), test.workspace, "character", test.id, test.version)
				if err != nil || available != test.available || name != test.expected {
					t.Fatalf("resolved character: %q %v %v", name, available, err)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
