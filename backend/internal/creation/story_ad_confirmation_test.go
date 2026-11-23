package creation

import (
	"errors"
	"testing"

	"dianying.local/backend/internal/identity"
)

func storyAdContentFixture() StoryboardContent {
	character := "11111111-1111-4111-8111-111111111111"
	return StoryboardContent{
		LicenseRegion: "CN", SchemaVersion: 1, Script: "角色走到柜台介绍商品", DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p",
		Characters:  []StoryboardCharacter{{ID: character, VersionID: "22222222-2222-4222-8222-222222222222"}},
		AudioTracks: []StoryboardAudio{},
		Shots:       []StoryboardShot{{ID: "shot-1", Title: "角色走到柜台并介绍商品", StartMs: "0", EndMs: "6000", Dialogue: "今天推荐这款商品", CharacterIDs: []string{character}}},
	}
}

func TestValidateStoryAdConfirmationRequiresRoleLicenseAndDialogue(t *testing.T) {
	content := storyAdContentFixture()
	licenses := map[string]bool{content.Characters[0].VersionID: true}
	if err := ValidateStoryAdConfirmation(content, licenses); err != nil {
		t.Fatal(err)
	}

	withoutLicense := map[string]bool{}
	if err := ValidateStoryAdConfirmation(content, withoutLicense); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("unlicensed role accepted: %v", err)
	}
	content.Shots[0].Dialogue = ""
	if err := ValidateStoryAdConfirmation(content, licenses); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("missing dialogue accepted: %v", err)
	}
}

func TestValidateStoryAdConfirmationRejectsUnmappedCharacterAndBrokenTimeline(t *testing.T) {
	content := storyAdContentFixture()
	content.Shots[0].CharacterIDs = []string{"33333333-3333-4333-8333-333333333333"}
	if err := ValidateStoryAdConfirmation(content, map[string]bool{content.Characters[0].VersionID: true}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("unmapped role accepted: %v", err)
	}
	content = storyAdContentFixture()
	content.Shots[0].EndMs = "5000"
	if err := ValidateStoryAdConfirmation(content, map[string]bool{content.Characters[0].VersionID: true}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("broken timeline accepted: %v", err)
	}
}
