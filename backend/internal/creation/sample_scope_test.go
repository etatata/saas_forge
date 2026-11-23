package creation

import (
	"errors"
	"testing"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/kernel"
)

func TestSamplePolicyRequiresExplicitPublishedSkillSelection(t *testing.T) {
	version := "00000000-0000-4000-8000-000000000001"
	other := "00000000-0000-4000-8000-000000000002"
	skill := catalog.DraftSkill{VersionID: &version, Workflow: "marketing_video", Available: true, SamplePolicy: catalog.SampleFirstV1}
	for _, tc := range []struct {
		name     string
		selected *string
		want     string
	}{
		{"default", nil, ""},
		{"other version", &other, ""},
		{"explicit", &version, catalog.SampleFirstV1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := selectedSamplePolicy(InputContent{SkillVersionID: tc.selected}, skill); got != tc.want {
				t.Fatalf("policy %q, want %q", got, tc.want)
			}
		})
	}
	if err := validateFrozenSamplePolicy(InputContent{SkillVersionID: &other, SamplePolicy: catalog.SampleFirstV1}, version, "marketing_video"); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("foreign frozen skill: %v", err)
	}
}

func TestPlanStoryboardSampleKeepsCompleteOriginalShots(t *testing.T) {
	content := documentFixture()
	content.DurationMs = "32000"
	content.Shots[0].EndMs = "12000"
	content.Shots[1].StartMs = "12000"
	content.Shots[1].EndMs = "20000"
	content.Shots = append(content.Shots, StoryboardShot{ID: "c", Title: "收尾", StartMs: "20000", EndMs: "32000", CharacterIDs: []string{}})
	doc := confirmedSampleDocument(t, content)

	got, err := PlanStoryboardSample(doc, 20000)
	if err != nil {
		t.Fatal(err)
	}
	if got.DurationMS != 32000 || got.FirstEndMS != 20000 || got.FirstShotCount != 2 || !got.RequiresContinuation() {
		t.Fatalf("unexpected split: %+v", got)
	}
	got, err = PlanStoryboardSample(doc, 19999)
	if err != nil || got.FirstEndMS != 12000 || got.FirstShotCount != 1 {
		t.Fatalf("window ending inside a shot: %+v, %v", got, err)
	}
}

func TestPlanStoryboardSampleKeepsShortAndExactLengthAsFinal(t *testing.T) {
	doc := confirmedSampleDocument(t, documentFixture())
	for _, window := range []int64{6000, 20000} {
		got, err := PlanStoryboardSample(doc, window)
		if err != nil || got.RequiresContinuation() || got.FirstEndMS != 6000 || got.FirstShotCount != 2 {
			t.Fatalf("window %d: %+v, %v", window, got, err)
		}
	}
}

func TestPlanStoryboardSampleRejectsEmptyPrefixOrChangedDocument(t *testing.T) {
	content := documentFixture()
	content.DurationMs = "26000"
	content.Shots[0].EndMs = "21000"
	content.Shots[1].StartMs = "21000"
	content.Shots[1].EndMs = "26000"
	doc := confirmedSampleDocument(t, content)
	if _, err := PlanStoryboardSample(doc, catalog.SampleFirstV1WindowMS); !errors.Is(err, ErrNoCompleteSampleShot) {
		t.Fatalf("empty prefix: %v", err)
	}
	doc.Content.Shots[0].Dialogue = "修改后的旁白"
	if _, err := PlanStoryboardSample(doc, 20000); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("changed document: %v", err)
	}
}

func confirmedSampleDocument(t *testing.T, content StoryboardContent) StoryboardDocument {
	t.Helper()
	digest, err := ValidateStoryboardContent(content)
	if err != nil {
		t.Fatal(err)
	}
	return StoryboardDocument{Confirmed: true, Digest: digest, Content: content}
}
