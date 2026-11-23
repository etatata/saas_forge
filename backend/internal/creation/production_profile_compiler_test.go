package creation

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"dianying.local/backend/internal/catalog"
)

func compilerProfile(t *testing.T) *ProductionProfileSource {
	t.Helper()
	p := catalog.StaticProductProfile()
	d, err := catalog.ProductionProfileDigest(p)
	if err != nil {
		t.Fatal(err)
	}
	return &ProductionProfileSource{SkillVersionID: profileSkillVersion, Digest: d, CompilerRule: ProductionProfileCompilerV1, Profile: p}
}

func TestProfileCompilerEquivalentPromptsPreserveSourceAndBindIdentity(t *testing.T) {
	in := shotCompilerFixture()
	legacy, err := CompileShots(in)
	if err != nil {
		t.Fatal(err)
	}
	in.RuleVersion = ProductionProfileCompilerV1
	in.ProductionProfile = compilerProfile(t)
	before, _ := json.Marshal(in)
	out, err := CompileShots(in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := CompileShots(in)
	if err != nil || !reflect.DeepEqual(out, again) {
		t.Fatal("unstable profile compile", err)
	}
	if out.Shots[0].VisualPrompt != legacy.Shots[0].VisualPrompt || out.Shots[0].MotionPrompt != legacy.Shots[0].MotionPrompt || !reflect.DeepEqual(out.Shots[0].Source, legacy.Shots[0].Source) {
		t.Fatal("baseline altered facts, dialogue, timeline or prompts")
	}
	if out.Digest == legacy.Digest || out.Shots[0].Digest == legacy.Shots[0].Digest || out.ProductionProfile == nil || out.ProductionProfile.Captions != "noto-cjk-v1" || out.ProductionProfile.Audio != "uploaded-narration-v1" {
		t.Fatal("profile source or reserved preset metadata missing")
	}
	first := out.Digest
	in.ProductionProfile.SkillVersionID = "22222222-2222-4222-8222-222222222222"
	changed, err := CompileShots(in)
	if err != nil || changed.Digest == first {
		t.Fatal("exact skill version not bound", err)
	}
	in.ProductionProfile.SkillVersionID = profileSkillVersion
	*out.ProductionProfile = ProductionProfileCompilation{}
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Fatal("compiled metadata aliased input")
	}
	oldPrompt, err := CompileScriptPrompt(ShotCompilerV1, "原需求", in.Content)
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := CompileScriptPrompt(in.RuleVersion, "原需求", in.Content, in.ProductionProfile)
	if err != nil || prompt != oldPrompt {
		t.Fatal("script baseline changed", err)
	}
	metadata, _ := json.Marshal(again.ProductionProfile)
	if strings.Contains(string(metadata), in.ProductionProfile.Profile.Name) {
		t.Fatal("display text leaked into compilation whitelist")
	}
}

func TestProfileCompilerRejectsMissingDriftedOrUnregisteredSources(t *testing.T) {
	for _, kind := range []string{"missing", "digest", "version", "compiler", "visual", "motion", "captions", "audio", "rhythm", "quality", "legacy-profile", "unknown-rule", "scope"} {
		t.Run(kind, func(t *testing.T) {
			in := shotCompilerFixture()
			in.RuleVersion = ProductionProfileCompilerV1
			in.ProductionProfile = compilerProfile(t)
			switch kind {
			case "missing":
				in.ProductionProfile = nil
			case "digest":
				in.ProductionProfile.Digest = strings.Repeat("a", 64)
			case "version":
				in.ProductionProfile.SkillVersionID = "bad"
			case "compiler":
				in.ProductionProfile.CompilerRule = ShotCompilerV1
			case "visual":
				in.ProductionProfile.Profile.Visual = "arbitrary-code"
			case "motion":
				in.ProductionProfile.Profile.Motion = "zoompan=secret"
			case "captions":
				in.ProductionProfile.Profile.Captions = "unknown"
			case "audio":
				in.ProductionProfile.Profile.Audio = "unknown"
			case "rhythm":
				in.ProductionProfile.Profile.Rhythm = "unknown"
			case "quality":
				in.ProductionProfile.Profile.Quality = "unknown"
			case "legacy-profile":
				in.RuleVersion = ShotCompilerV1
			case "unknown-rule":
				in.RuleVersion = "future-compiler"
			case "scope":
				in.Limits.DurationMs = "5000"
			}
			if _, err := CompileShots(in); err == nil {
				t.Fatal("invalid compile accepted")
			}
			if kind != "scope" {
				if _, err := CompileScriptPrompt(in.RuleVersion, "原需求", in.Content, in.ProductionProfile); err == nil {
					t.Fatal("invalid script source accepted")
				}
			}
		})
	}
}
