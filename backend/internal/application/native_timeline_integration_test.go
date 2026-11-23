package application

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func TestNativeTimelinePreviewQuoteAndReleaseKeepExplicitScope(t *testing.T) {
	f, admitted, _ := m1GenerationFixtureWithPlan(t, selectCompilerProfile(t), func(p *catalog.MarketingPlan) { p.MaxShots = 2; p.MaxKeyframes = 2 })
	completeSyntheticPreview(t, f, admitted.VideoTaskID, nil)
	ctx := context.Background()
	summary, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil {
		t.Fatal(err)
	}
	c, _, _ := nativeTimelineFixture(t, "6")
	source := summary.ProductionProfile
	c.ProductionProfile = &creation.StoryboardProfileReference{SkillVersionID: source.SkillVersionID, ProfileKey: source.Profile.Key, Digest: source.Digest}
	doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: c})
	if err != nil {
		t.Fatal(err)
	}
	in := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Key: "native-timeline"}
	before := nativeAdmissionFacts(t, f)
	candidate, err := f.service.PreviewNativeVideoPlan(ctx, f.session, f.wid, f.project, in)
	if err != nil || candidate.Plan.TotalNativeSeconds != "7" || candidate.AdditionalCredits == "0" || candidate.DocumentDigest != doc.Digest {
		t.Fatal("preview lost original scope", candidate, err)
	}
	again, err := f.service.PreviewNativeVideoPlan(ctx, f.session, f.wid, f.project, in)
	if err != nil || !reflect.DeepEqual(candidate, again) || !reflect.DeepEqual(before, nativeAdmissionFacts(t, f)) {
		t.Fatal("preview changed execution or money", err)
	}
	stale := in
	stale.ExpectedRevision = "0"
	if _, err = f.service.PreviewNativeVideoPlan(ctx, f.session, f.wid, f.project, stale); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("stale source planned", err)
	}
	doc.Content.NativeVideoPlan = &candidate.Plan
	doc, err = f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Content: doc.Content})
	if err != nil {
		t.Fatal(err)
	}
	doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0"})
	if err != nil {
		t.Fatal(err)
	}
	in.ExpectedRevision = doc.Revision
	before = nativeAdmissionFacts(t, f)
	if _, err = f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, in); !errors.Is(err, billing.ErrAdditionalQuoteRequired) {
		t.Fatal("unconfirmed native excess queued", err)
	}
	if !reflect.DeepEqual(before, nativeAdmissionFacts(t, f)) {
		t.Fatal("rejection changed original financial facts")
	}
	quote, err := f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, in)
	if err != nil || quote.QuoteID == "" || quote.AdditionalCredits != candidate.AdditionalCredits {
		t.Fatal("explicit increment not available", quote, err)
	}
	in.QuoteID = quote.QuoteID
	released, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, in)
	if err != nil {
		t.Fatal("confirmed exact increment did not authorize", err)
	}
	before = nativeAdmissionFacts(t, f)
	restored, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, in)
	var originalDoc, restoredDoc creation.StoryboardDocument
	originalErr := json.Unmarshal(released.Snapshot, &originalDoc)
	restoredErr := json.Unmarshal(restored.Snapshot, &restoredDoc)
	originalJSON, _ := json.Marshal(originalDoc)
	restoredJSON, _ := json.Marshal(restoredDoc)
	// PostgreSQL jsonb normalizes raw key order/spacing; compare the exact
	// document identity and decoded content, alongside every financial fact.
	if err != nil || released.ID != restored.ID || released.JobID != restored.JobID || released.RunID != restored.RunID || released.Digest != restored.Digest || released.Revision != restored.Revision || originalErr != nil || restoredErr != nil || string(originalJSON) != string(restoredJSON) || !reflect.DeepEqual(before, nativeAdmissionFacts(t, f)) {
		t.Fatal("replay repeated reservation or queue", err)
	}
	budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil || requireStoryboardNativeVideo(budget, doc.Content) != nil {
		t.Fatal("consumed increment did not cover actual native requests", err)
	}
	// A shorter edited total still conflicts with this original fixed plan.
	// A valid document revision cannot silently change the purchased result.
	doc.Content.NativeVideoPlan = nil
	doc.Content.DurationMs = "5500"
	doc.Content.Shots[1].EndMs = "5500"
	doc, err = f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Content: doc.Content})
	if err != nil {
		t.Fatal(err)
	}
	in.ExpectedRevision = doc.Revision
	before = nativeAdmissionFacts(t, f)
	if _, err = f.service.PreviewNativeVideoPlan(ctx, f.session, f.wid, f.project, in); !errors.Is(err, ErrMarketingPlanLimit) {
		t.Fatal("fixed total changed under native planning", err)
	}
	if !reflect.DeepEqual(before, nativeAdmissionFacts(t, f)) {
		t.Fatal("fixed-total conflict changed execution or money")
	}
}
