package application

import (
	"encoding/json"
	"testing"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/filevault"
)

func nativeTimelineFixture(t *testing.T, maximum string) (creation.StoryboardContent, []billing.QuoteLineSnapshot, *creation.ProductionProfileSource) {
	t.Helper()
	c := nativeAdmissionContent("2400")
	c.SchemaVersion = 2
	cues := []creation.StoryboardCaptionCue{}
	c.CaptionCues = &cues
	p := catalog.StaticProductProfile()
	digest, _ := catalog.ProductionProfileDigest(p)
	source := &creation.ProductionProfileSource{SkillVersionID: "11111111-1111-4111-8111-111111111111", Digest: digest, CompilerRule: creation.ProductionProfileCompilerV1, Profile: p}
	c.ProductionProfile = &creation.StoryboardProfileReference{SkillVersionID: source.SkillVersionID, ProfileKey: p.Key, Digest: digest}
	line := billing.QuoteLineSnapshot{QuoteLineSpec: billing.QuoteLineSpec{Key: "video", CapabilityCode: "video.image_to_video", Unit: "second", MaxQuantity: maximum, CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), TierSpec: json.RawMessage(`{"resolution":"720P"}`)}}
	return c, []billing.QuoteLineSnapshot{line}, source
}

func TestNativeTimelineCoverageQuotesActualRequestsBeforeExplicitGrant(t *testing.T) {
	c, lines, _ := nativeTimelineFixture(t, "6")
	id := "00000000-0000-4000-8000-000000000001"
	spec := lines[0].QuoteLineSpec
	spec.CapabilityVersionID, spec.TierID, spec.TierVersionID, spec.PriceVersionID = id, id, id, id
	spec.Quantity, spec.CreditsPerUnit = "6", "3"
	calc, err := billing.CalculateQuote([]billing.QuoteLineSpec{spec})
	if err != nil {
		t.Fatal(err)
	}
	b := billing.MarketingBudget{Lines: calc.Lines}
	p, err := m1NativeVideoPlan(c, b.Lines)
	if err != nil {
		t.Fatal(err)
	}
	c.NativeVideoPlan = &p
	coverage, err := storyboardCoverage(b, c)
	// Existing billing quotes carry full next capacity and credit the original
	// grant; retain that financial representation instead of inventing delta units.
	if err != nil || len(coverage.Additional) != 1 || coverage.Additional[0].MaxQuantity != "7" || coverage.Additional[0].CoveredCredits != "18" || coverage.AdditionalCredits != 3 {
		t.Fatal("native excess did not become an explicit incremental quote", coverage, err)
	}
	if requireStoryboardNativeVideo(b, c) == nil {
		t.Fatal("unconsumed proposal authorized execution")
	}
	proposed := b
	proposed.Lines = coverage.Combined
	if err = requireStoryboardNativeVideo(proposed, c); err != nil {
		t.Fatal(err)
	}
}

func TestNativeTimelineRuntimeAndCompositionUseExplicitMapping(t *testing.T) {
	c, _, _ := nativeTimelineFixture(t, "10")
	// A fixed native set must survive recovery; 2.4s edits request 5s, not 3s.
	p, err := creation.PlanNativeVideo(c, []int{5, 10}, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	c.NativeVideoPlan = &p
	scope := m1GenerationScope{document: c, shot: c.Shots[0], externalID: "original-job"}
	if n, err := m1RecoveryVideoSeconds(scope); err != nil || n != 5 {
		t.Fatal("recovery changed original native request", n, err)
	}
	fact := filevault.ReadyFileVersion{SHA256: "abc"}
	shot, err := m1CompositionShot(c, c.Shots[0], fact)
	if err != nil || shot.StartMS != 0 || shot.DurationMS != 2400 {
		t.Fatal("composition lost explicit crop", shot, err)
	}
}

func TestNativeTimelineCompositionKeepsIndependentCuesAndExactAudioGains(t *testing.T) {
	c, _, _ := nativeTimelineFixture(t, "7")
	c.Shots[0].Dialogue = "商品"
	c.Shots[1].Dialogue = "欢迎"
	gain, musicGain := 700, 250
	c.AudioTracks = []creation.StoryboardAudio{{ID: "voice", FileVersionID: "11111111-1111-4111-8111-111111111111", FileSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Role: "narration", GainMilli: &gain, StartMs: "0", EndMs: "6000", OffsetMs: "500"}}
	digest, err := creation.ValidateStoryboardContent(c)
	if err != nil {
		t.Fatal(err)
	}
	doc := creation.StoryboardDocument{Revision: "1", ProjectRevision: "0", Content: c, Digest: digest}
	candidate, err := creation.BuildNarrationAlignment(doc, creation.NarrationAlignmentInput{ExpectedRevision: "1", ExpectedProjectRevision: "0", TrackID: "voice", Transcript: "商品欢迎", Method: "imported_timestamps", Sentences: []creation.NarrationSentence{{StartMs: "1000", EndMs: "3500", Text: "商品"}, {StartMs: "4500", EndMs: "6000", Text: "欢迎"}}})
	if err != nil {
		t.Fatal(err)
	}
	c, err = creation.ApplyNarrationAlignment(doc, candidate)
	if err != nil {
		t.Fatal(err)
	}
	music := c.AudioTracks[0]
	music.ID = "music"
	music.Role = "background_music"
	music.GainMilli = &musicGain
	c.AudioTracks = append(c.AudioTracks, music)
	captions := m1CompositionCaptions(c)
	if len(captions) != 2 || captions[0].StartMS != 500 || captions[0].EndMS != 3000 || captions[1].StartMS != 4000 {
		t.Fatal("shot windows replaced independent captions", captions)
	}
	for i, want := range []int{700, 250} {
		track, err := m1CompositionTrack(c, c.AudioTracks[i], filevault.ReadyFileVersion{SHA256: c.AudioTracks[i].FileSHA256})
		if err != nil || track.GainMilli != want || track.StartMS != 500 || track.DurationMS != 6000 {
			t.Fatal("audio placement/trim/gain lost", track, err)
		}
	}
	if _, err = m1CompositionTrack(c, c.AudioTracks[0], filevault.ReadyFileVersion{SHA256: "different"}); err == nil {
		t.Fatal("wrong exact audio bytes accepted")
	}
}

func TestNativeTimelineAdmissionUsesNativeTotalAndKeepsOldRulesClosed(t *testing.T) {
	c, lines, _ := nativeTimelineFixture(t, "7")
	p, err := m1NativeVideoPlan(c, lines)
	if err != nil {
		t.Fatal(err)
	}
	c.NativeVideoPlan = &p
	if err = requireStoryboardNativeVideo(billing.MarketingBudget{Lines: lines}, c); err != nil {
		t.Fatal("covered native requests rejected", err)
	}
	lines[0].MaxQuantity = "6"
	if err = requireStoryboardNativeVideo(billing.MarketingBudget{Lines: lines}, c); err == nil {
		t.Fatal("editing six seconds concealed seven requested native seconds")
	}
	c.NativeVideoPlan = nil
	if err = requireStoryboardNativeVideo(billing.MarketingBudget{Lines: lines}, c); err == nil {
		t.Fatal("new timeline without explicit plan admitted")
	}
}

func TestNativeTimelineCompilerBindsProfilePlanAndLegalNativeSet(t *testing.T) {
	c, lines, source := nativeTimelineFixture(t, "7")
	p, err := m1NativeVideoPlan(c, lines)
	if err != nil {
		t.Fatal(err)
	}
	c.NativeVideoPlan = &p
	plan := catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 2, MaxKeyframes: 2}
	compiled, err := m1CompileContent(c, plan, lines, creation.NativeVideoRuleV1, source)
	if err != nil || len(compiled.Shots) != 2 {
		t.Fatal("new registered compiler rejected explicit source", err)
	}
	if _, err = m1CompileContent(c, plan, lines, creation.ProductionProfileCompilerV1, source); err == nil {
		t.Fatal("old compiler consumed new timeline")
	}
	plan.DurationMs = "5000"
	if _, err = m1CompileContent(c, plan, lines, creation.NativeVideoRuleV1, source); err == nil {
		t.Fatal("fixed total duration changed under native mapping")
	}
}
