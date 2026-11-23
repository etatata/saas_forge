package creation

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func shotCompilerFixture() ShotCompileInput {
	return ShotCompileInput{RuleVersion: ShotCompilerV1, ConstraintDigest: strings.Repeat("a", 64), Limits: ShotCompileLimits{MaxShots: 1, MaxKeyframes: 1, DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", VisualPromptBytes: 3200, MotionPromptBytes: 3200, SourceBytes: 3000}, Content: StoryboardContent{SchemaVersion: 1, LicenseRegion: "CN", Script: "无品牌白色陶瓷杯，纯色背景，聚焦杯口与把手", DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", Characters: []StoryboardCharacter{}, AudioTracks: []StoryboardAudio{}, Shots: []StoryboardShot{{ID: "shot-1", Title: "杯口与把手特写", StartMs: "0", EndMs: "6000", Dialogue: "杯子 [角色:小白] 与小白兔，每天好心情", CharacterIDs: []string{}}}}}
}
func TestShotCompilerDeterministicPreservesFactsDialogueTimelineAndReferences(t *testing.T) {
	in := shotCompilerFixture()
	id := "00000000-0000-4000-8000-000000000001"
	version := "00000000-0000-4000-8000-000000000002"
	frame := "00000000-0000-4000-8000-000000000003"
	in.Content.Characters = []StoryboardCharacter{{ID: id, VersionID: version}}
	in.Content.Shots[0].CharacterIDs = []string{id}
	in.Content.Shots[0].KeyframeVersionID = &frame
	before, _ := json.Marshal(in)
	first, e := CompileShots(in)
	if e != nil {
		t.Fatal(e)
	}
	again, e := CompileShots(in)
	if e != nil || !reflect.DeepEqual(first, again) {
		t.Fatal("unstable compile", e)
	}
	if first.RuleVersion != ShotCompilerV1 || len(first.Digest) != 64 || len(first.Shots) != 1 || len(first.Shots[0].Digest) != 64 {
		t.Fatal("missing compilation proof", first)
	}
	if !reflect.DeepEqual(first.Shots[0].Source, in.Content.Shots[0]) {
		t.Fatal("shot source altered")
	}
	shot := first.Shots[0]
	if !strings.Contains(shot.VisualPrompt, in.Content.Script) || !strings.Contains(shot.VisualPrompt, shot.Source.Title) || strings.Contains(shot.VisualPrompt, shot.Source.Dialogue) || strings.Contains(shot.MotionPrompt, shot.Source.Dialogue) {
		t.Fatal("visual facts lost or dialogue copied")
	}
	if !strings.Contains(shot.MotionPrompt, in.Content.Script) || shot.VisualPrompt == shot.MotionPrompt {
		t.Fatal("motion lacks product facts or differs only by accident")
	}
	if _, e = first.Shot("missing"); e == nil {
		t.Fatal("unknown shot matched")
	}
	// Compiled data must own its exact references, never mutate a confirmed input.
	first.Shots[0].Source.CharacterIDs[0] = "changed"
	*first.Shots[0].Source.KeyframeVersionID = "changed"
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Fatal("compiled result aliased original references")
	}
}
func TestShotCompilerRejectsUnknownRuleMissingFieldsAndExpandedScope(t *testing.T) {
	for _, kind := range []string{"rule", "missing-facts", "missing-title", "dialogue-only", "timeline", "duration", "aspect", "resolution", "shots", "keyframes", "visual-bytes", "motion-bytes", "constraint"} {
		t.Run(kind, func(t *testing.T) {
			in := shotCompilerFixture()
			switch kind {
			case "rule":
				in.RuleVersion = "shot-compiler-future"
			case "missing-facts":
				in.Content.Script = ""
			case "missing-title":
				in.Content.Shots[0].Title = ""
			case "dialogue-only":
				in.Content.Script = in.Content.Shots[0].Dialogue
			case "timeline":
				in.Content.Shots[0].EndMs = "6001"
			case "duration":
				in.Limits.DurationMs = "5000"
			case "aspect":
				in.Limits.AspectRatio = "16:9"
			case "resolution":
				in.Limits.Resolution = "1080p"
			case "shots":
				in.Limits.MaxShots = 0
			case "keyframes":
				in.Limits.MaxKeyframes = 0
			case "visual-bytes":
				in.Limits.VisualPromptBytes = 10
			case "motion-bytes":
				in.Limits.MotionPromptBytes = 10
			case "constraint":
				in.ConstraintDigest = "private prompt"
			}
			before, _ := json.Marshal(in)
			_, e := CompileShots(in)
			if e == nil {
				t.Fatal("invalid compile accepted")
			}
			if kind == "rule" && !errors.Is(e, ErrShotRuleUnavailable) {
				t.Fatal(e)
			}
			after, _ := json.Marshal(in)
			if string(before) != string(after) {
				t.Fatal("rejected input rewritten")
			}
		})
	}
}
func TestShotCompilerDigestBindsConstraintReferencesAndUnmodifiedText(t *testing.T) {
	original := shotCompilerFixture()
	base, e := CompileShots(original)
	if e != nil {
		t.Fatal(e)
	}
	for _, kind := range []string{"facts", "title", "dialogue", "constraint", "reference"} {
		t.Run(kind, func(t *testing.T) {
			in := shotCompilerFixture()
			switch kind {
			case "facts":
				in.Content.Script += "，无包装"
			case "title":
				in.Content.Shots[0].Title += "，柔光"
			case "dialogue":
				in.Content.Shots[0].Dialogue += " [保留原文]"
			case "constraint":
				in.ConstraintDigest = strings.Repeat("b", 64)
			case "reference":
				id := "00000000-0000-4000-8000-000000000003"
				in.Content.Shots[0].KeyframeVersionID = &id
			}
			next, e := CompileShots(in)
			if e != nil || base.Digest == next.Digest || base.Shots[0].Digest == next.Shots[0].Digest {
				t.Fatal("changed input not bound", kind, e)
			}
			if kind == "dialogue" && (base.Shots[0].VisualPrompt != next.Shots[0].VisualPrompt || base.Shots[0].MotionPrompt != next.Shots[0].MotionPrompt) {
				t.Fatal("dialogue changed visual/motion")
			}
		})
	}
}

func TestShotCompilerRetainsOriginalCombinedSourceByteLimit(t *testing.T) {
	in := shotCompilerFixture()
	in.Content.Shots[0].Dialogue = strings.Repeat("x", 3000)
	if _, e := CompileShots(in); e == nil {
		t.Fatal("old combined source limit expanded")
	}
}
func TestShotCompilerScriptTemplateIsDeterministicAndRuleBound(t *testing.T) {
	in := shotCompilerFixture()
	first, e := CompileScriptPrompt(in.RuleVersion, "原始商品需求", in.Content)
	if e != nil {
		t.Fatal(e)
	}
	again, e := CompileScriptPrompt(in.RuleVersion, "原始商品需求", in.Content)
	if e != nil || first != again || !strings.Contains(first, "原始商品需求") {
		t.Fatal("script template changed", e)
	}
	if _, e = CompileScriptPrompt("shot-compiler-future", "原始商品需求", in.Content); !errors.Is(e, ErrShotRuleUnavailable) {
		t.Fatal("unknown script template allowed", e)
	}
}

func TestShotCompilerKeepsLargerFrozenKeyframeCeilingWithoutAddingOutputs(t *testing.T) {
	in := shotCompilerFixture()
	in.Limits.MaxKeyframes = 600
	out, e := CompileShots(in)
	if e != nil || len(out.Shots) != 1 {
		t.Fatal("valid original ceiling rejected or expanded", e)
	}
}
