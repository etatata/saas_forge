package application

import (
	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	"encoding/json"
	"strings"
	"testing"
)

func TestM1ScriptCannotPublishBeyondKeyframeOrPromptBounds(t *testing.T) {
	for _, kind := range []string{"keyframe-count", "prompt-bytes", "template-timeline"} {
		t.Run(kind, func(t *testing.T) {
			plan := catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 2, MaxKeyframes: 2}
			template := m1ScriptTemplate(plan, "CN")
			actual := m1ScriptTemplate(plan, "CN")
			switch kind {
			case "keyframe-count":
				plan.MaxKeyframes = 1
			case "prompt-bytes":
				actual.Script = strings.Repeat("x", 4000)
			case "template-timeline":
				actual.Shots[0].EndMs = "1"
				actual.Shots[1].StartMs = "1"
			}
			if m1ValidScript(actual, template, plan) {
				t.Fatal("generated script escaped selected workflow bound", kind)
			}
		})
	}
}
func TestM1PreviewPlanChecksFrozenImageQuoteQuantity(t *testing.T) {
	plan := catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 2, MaxKeyframes: 2}
	doc := m1ScriptTemplate(plan, "CN")
	digest, _ := creation.ValidateStoryboardContent(doc)
	for _, tc := range []struct {
		unit, maximum string
		allowed       bool
	}{{"image", "1", false}, {"image", "2", true}, {"request", "2", true}, {"call", "2", true}, {"unit", "2", true}, {"second", "2", false}, {"", "2", false}} {
		dag, e := m1PreviewPlan(creation.StageOutput{Content: &doc, Digest: digest}, []billing.QuoteLineSnapshot{{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "image.generate", Unit: tc.unit, MaxQuantity: tc.maximum, TierSpec: json.RawMessage(`{"width":928,"height":1664}`)}}})
		if (e == nil) != tc.allowed || tc.allowed && len(dag.Nodes) != 2 {
			t.Fatalf("image unit=%q maximum=%s nodes=%d error=%v", tc.unit, tc.maximum, len(dag.Nodes), e)
		}
	}
}

func TestM1CostHoldCannotBorrowLowerResolutionBoundForSameModel(t *testing.T) {
	g := &m1Generator{cfg: M1GenerationConfig{Models: map[string]M1ModelLimit{"video.image_to_video": {Model: "wan-approved", PerSecondMicros: 600000, SpecDigest: m1Digest(json.RawMessage(`{"resolution":"720P"}`))}}, Budget: ai.ExecutionBudgetPolicy{LimitMicros: 50000000}}}
	scope := m1GenerationScope{attempt: ai.Attempt{AttemptInput: ai.AttemptInput{Selection: ai.AttemptSelection{CapabilityCode: "video.image_to_video", Model: "wan-approved"}}}, line: billing.QuoteLineSnapshot{QuoteLineSpec: billing.QuoteLineSpec{TierSpec: json.RawMessage(`{"resolution":"1080P"}`)}}}
	if _, e := g.requestHold(scope, ai.EvidenceMetadata{Model: "wan-approved", Duration: 6, Resolution: "1080P"}); e == nil {
		t.Fatal("same model borrowed lower-resolution cost bound")
	}
}

func TestM1PromptsKeepDialogueOutOfVisualAndMotionInstructions(t *testing.T) {
	doc := m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 1, MaxKeyframes: 1}, "CN")
	doc.Script = "无品牌白色陶瓷杯，纯色背景"
	doc.Shots[0].Dialogue = "仅供口播的绝密对白"
	visual, e := m1ImagePrompt(doc, doc.Shots[0])
	if e != nil || strings.Contains(visual, doc.Shots[0].Dialogue) {
		t.Fatal("dialogue leaked into visual prompt", e)
	}
	motion, e := m1VideoPrompt(doc, doc.Shots[0])
	if e != nil || strings.Contains(motion, doc.Shots[0].Dialogue) || motion == visual {
		t.Fatal("motion and visual prompts not separated", e)
	}
}

func TestM1VisualPromptPreservesGeneratedProductFacts(t *testing.T) {
	document := m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 1, MaxKeyframes: 1}, "CN")
	document.Script = "无品牌白色陶瓷杯特写，纯色背景，聚焦杯口与把手"
	document.Shots[0].Title = "简约日用好物"
	document.Shots[0].Dialogue = "每天都有好心情"
	prompt, e := m1ImagePrompt(document, document.Shots[0])
	if e != nil || !strings.Contains(prompt, document.Script) || strings.Contains(prompt, document.Shots[0].Dialogue) {
		t.Fatal("visual product facts lost or dialogue mixed", e)
	}
}

func TestM1VisualPromptRejectsDialogueAsOnlyProductDescription(t *testing.T) {
	doc := creation.StoryboardContent{Script: "仅供口播的台词", AspectRatio: "9:16"}
	shot := creation.StoryboardShot{Title: "商品", Dialogue: doc.Script}
	if _, e := m1ImagePrompt(doc, shot); e == nil {
		t.Fatal("ambiguous dialogue used as visual product facts")
	}
}
