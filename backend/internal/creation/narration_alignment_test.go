package creation

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"dianying.local/backend/internal/identity"
)

func narrationInput() NarrationAlignmentInput {
	return NarrationAlignmentInput{ExpectedRevision: "1", ExpectedProjectRevision: "0", TrackID: "voice", Transcript: "新品欢迎到店", Method: "imported_timestamps", Sentences: []NarrationSentence{{StartMs: "700", EndMs: "1900", Text: "新品"}, {StartMs: "3800", EndMs: "6000", Text: "欢迎到店"}}}
}

func TestNarrationPreviewAndAdoptionKeepVersionsAndRejectStaleCandidates(t *testing.T) {
	_, base := memoryProjectService()
	project := identity.NewID()
	base.projects["space:"+project] = ProjectFact{Revision: 0}
	doc := narrationDocument(t)
	doc.ID = identity.NewID()
	doc.Confirmed = true
	m := &documentMemory{projectMemory: base, current: &doc, versions: map[string]StoryboardDocument{"1": doc}}
	s := New(nil, nil).WithDocumentTransactions(func(_ context.Context, _ identity.Session, _ string, fn func(DocumentStore) error) error {
		return fn(m)
	})
	ctx := context.Background()
	candidate, err := s.PreviewNarrationAlignment(ctx, identity.Session{}, "space", project, narrationInput())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.versions) != 1 || m.current.Revision != "1" || !m.current.Confirmed {
		t.Fatal("preview wrote a revision")
	}
	m.referenceErr = identity.ErrForbidden
	if _, err = s.AdoptNarrationAlignment(ctx, identity.Session{}, "space", project, candidate); err == nil {
		t.Fatal("source denial bypassed")
	}
	m.referenceErr = nil
	saved, err := s.AdoptNarrationAlignment(ctx, identity.Session{}, "space", project, candidate)
	if err != nil || saved.Revision != "2" || saved.Confirmed {
		t.Fatal("adoption did not create an unconfirmed revision", saved, err)
	}
	replay, err := s.AdoptNarrationAlignment(ctx, identity.Session{}, "space", project, candidate)
	if err != nil || replay.Digest != saved.Digest || replay.Revision != "2" || len(m.versions) != 2 {
		t.Fatal("same candidate was applied twice", err)
	}
	changed := candidate
	changed.Input.Method = "manual_correction"
	if _, err = s.AdoptNarrationAlignment(ctx, identity.Session{}, "space", project, changed); err == nil {
		t.Fatal("changed candidate accepted under old digest")
	}
	if !m.versions["1"].Confirmed || m.versions["1"].Content.CaptionAlignments != nil {
		t.Fatal("old confirmation rewritten")
	}
	base.projects["space:"+project] = ProjectFact{Revision: 1}
	recovered, err := s.AdoptNarrationAlignment(ctx, identity.Session{}, "space", project, candidate)
	if err != nil || recovered.Revision != "2" || len(m.versions) != 2 {
		t.Fatal("project revision change lost original committed adoption", err)
	}
}

func TestNarrationConfirmationRequiresReviewedAlignment(t *testing.T) {
	_, base := memoryProjectService()
	project := identity.NewID()
	base.projects["space:"+project] = ProjectFact{Revision: 0}
	doc := narrationDocument(t)
	doc.ID = identity.NewID()
	m := &documentMemory{projectMemory: base, current: &doc, versions: map[string]StoryboardDocument{"1": doc}}
	s := New(nil, nil).WithDocumentTransactions(func(_ context.Context, _ identity.Session, _ string, fn func(DocumentStore) error) error {
		return fn(m)
	})
	if _, err := s.ConfirmDocument(context.Background(), identity.Session{}, "space", project, DocumentConfirmation{ExpectedRevision: "1", ExpectedProjectRevision: "0"}); err == nil {
		t.Fatal("unreviewed narration confirmed")
	}
}

func narrationDocument(t *testing.T) StoryboardDocument {
	c := timelineFixture(t)
	digest, err := ValidateStoryboardContent(c)
	if err != nil {
		t.Fatal(err)
	}
	return StoryboardDocument{Revision: "1", ProjectRevision: "0", Content: c, Digest: digest}
}

func TestNarrationCandidateKeepsMeasuredSilenceAndDoesNotEstimateWords(t *testing.T) {
	doc := narrationDocument(t)
	in := narrationInput()
	before, _ := json.Marshal(doc)
	candidate, err := BuildNarrationAlignment(doc, in)
	if err != nil {
		t.Fatal(err)
	}
	if candidate.CaptionCues[0].StartMs != "200" || candidate.CaptionCues[0].EndMs != "1400" || candidate.CaptionCues[1].StartMs != "3300" || candidate.CaptionCues[1].EndMs != "5500" {
		t.Fatal("actual source timestamps or silence were redistributed", candidate.CaptionCues)
	}
	again, err := BuildNarrationAlignment(doc, in)
	if err != nil || !reflect.DeepEqual(candidate, again) {
		t.Fatal("same source/input produced another candidate", err)
	}
	after, _ := json.Marshal(doc)
	if string(before) != string(after) {
		t.Fatal("preview mutated original input")
	}
	in.Method = "manual_correction"
	in.Sentences[0].EndMs = "1950"
	corrected, err := BuildNarrationAlignment(doc, in)
	if err != nil || corrected.Digest == candidate.Digest || corrected.CaptionCues[0].EndMs != "1450" {
		t.Fatal("manual correction lost its source or exact timing", err)
	}
}

func TestNarrationCandidatePreservesReviewedChineseLongSentence(t *testing.T) {
	doc := narrationDocument(t)
	long := "这是用户逐字核对的中文长句，保留原来的标点、措辞和真实停顿，不按文字长度推算声音位置。"
	doc.Content.DurationMs = "20000"
	doc.Content.AudioTracks[0].EndMs = "20000"
	doc.Content.Shots[0].EndMs = "10000"
	doc.Content.Shots[0].Dialogue = long
	doc.Content.Shots[1].StartMs = "10000"
	doc.Content.Shots[1].EndMs = "20000"
	doc.Content.Shots[1].Dialogue = "最后一句。"
	doc.Digest, _ = ValidateStoryboardContent(doc.Content)
	in := narrationInput()
	in.Transcript = long + "最后一句。"
	in.Method = "manual_correction"
	in.Sentences = []NarrationSentence{{StartMs: "1000", EndMs: "9500", Text: long}, {StartMs: "12000", EndMs: "19500", Text: "最后一句。"}}
	candidate, err := BuildNarrationAlignment(doc, in)
	if err != nil || candidate.CaptionCues[0].Text != long || candidate.CaptionCues[0].StartMs != "500" || candidate.CaptionCues[1].StartMs != "11500" {
		t.Fatal("reviewed long sentence or measured silence changed", err)
	}
}

func TestNarrationCandidateRejectsTextTimingAndSourceDrift(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*StoryboardDocument, *NarrationAlignmentInput)
	}{
		{"missing characters", func(_ *StoryboardDocument, in *NarrationAlignmentInput) { in.Sentences[1].Text = "欢迎" }},
		{"different reviewed words", func(_ *StoryboardDocument, in *NarrationAlignmentInput) { in.Transcript = "改写新品" }},
		{"overlap", func(_ *StoryboardDocument, in *NarrationAlignmentInput) { in.Sentences[1].StartMs = "1899" }},
		{"before trim", func(_ *StoryboardDocument, in *NarrationAlignmentInput) { in.Sentences[0].StartMs = "499" }},
		{"after trim", func(_ *StoryboardDocument, in *NarrationAlignmentInput) { in.Sentences[1].EndMs = "6501" }},
		{"missing timestamps", func(_ *StoryboardDocument, in *NarrationAlignmentInput) { in.Sentences[0].StartMs = "" }},
		{"false automatic provenance", func(_ *StoryboardDocument, in *NarrationAlignmentInput) { in.Method = "automatic" }},
		{"wrong track", func(_ *StoryboardDocument, in *NarrationAlignmentInput) { in.TrackID = "missing" }},
		{"old revision", func(_ *StoryboardDocument, in *NarrationAlignmentInput) { in.ExpectedRevision = "0" }},
		{"changed source sha", func(doc *StoryboardDocument, _ *NarrationAlignmentInput) {
			doc.Content.AudioTracks[0].FileSHA256 = strings.Repeat("b", 64)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, in := narrationDocument(t), narrationInput()
			tc.change(&doc, &in)
			if _, err := BuildNarrationAlignment(doc, in); err == nil {
				t.Fatal("invalid or changed alignment source accepted")
			}
		})
	}
}

func TestNarrationCandidateCannotMoveToAnotherDocumentWithIdenticalContent(t *testing.T) {
	doc := narrationDocument(t)
	doc.ID = identity.NewID()
	doc.WorkspaceID = identity.NewID()
	doc.ProjectID = identity.NewID()
	candidate, err := BuildNarrationAlignment(doc, narrationInput())
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*StoryboardDocument){func(d *StoryboardDocument) { d.ID = identity.NewID() }, func(d *StoryboardDocument) { d.WorkspaceID = identity.NewID() }, func(d *StoryboardDocument) { d.ProjectID = identity.NewID() }} {
		other := doc
		change(&other)
		if _, err := ApplyNarrationAlignment(other, candidate); err == nil {
			t.Fatal("same bytes allowed candidate to migrate to another source identity")
		}
	}
}

func TestNarrationAlignmentEvidenceRejectsEditsToWordsClipAndCues(t *testing.T) {
	doc := narrationDocument(t)
	candidate, err := BuildNarrationAlignment(doc, narrationInput())
	if err != nil {
		t.Fatal(err)
	}
	c, err := ApplyNarrationAlignment(doc, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if err = RequireNarrationAlignments(c); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*StoryboardContent){
		func(c *StoryboardContent) { c.AudioTracks[0].OffsetMs = "501" },
		func(c *StoryboardContent) { c.AudioTracks[0].FileSHA256 = strings.Repeat("b", 64) },
		func(c *StoryboardContent) { c.Shots[0].Dialogue = "新文字" },
		func(c *StoryboardContent) { (*c.CaptionCues)[0].Text = "新文字" },
		func(c *StoryboardContent) { (*c.CaptionCues)[0].StartMs = "201" },
	} {
		raw, _ := json.Marshal(c)
		var changed StoryboardContent
		_ = json.Unmarshal(raw, &changed)
		change(&changed)
		if _, err = ValidateStoryboardContent(changed); err == nil {
			t.Fatal("old alignment survived source edit")
		}
	}
}
