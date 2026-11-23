package creation

import "testing"

func translationInput() TranslationAlignmentInput {
	return TranslationAlignmentInput{
		SourceLanguage:           "zh-CN",
		TargetLanguage:           "en-US",
		SupportedTargetLanguages: []string{"en-US"},
		TrackID:                  "voice",
		SourceTranscript:         "新品欢迎到店",
		Sentences:                []NarrationSentence{{StartMs: "700", EndMs: "1900", Text: "New product"}, {StartMs: "3800", EndMs: "6000", Text: "Welcome to our store"}},
	}
}

func TestValidateTranslationAlignmentRequiresAudioLanguageAndMappedText(t *testing.T) {
	doc := narrationDocument(t)
	if err := ValidateTranslationAlignment(doc.Content, translationInput()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*StoryboardContent, *TranslationAlignmentInput){
		"missing audio":      func(c *StoryboardContent, _ *TranslationAlignmentInput) { c.AudioTracks = nil },
		"unsupported target": func(_ *StoryboardContent, in *TranslationAlignmentInput) { in.TargetLanguage = "fr-FR" },
		"empty translation":  func(_ *StoryboardContent, in *TranslationAlignmentInput) { in.Sentences[0].Text = "" },
		"outside track":      func(_ *StoryboardContent, in *TranslationAlignmentInput) { in.Sentences[1].EndMs = "7000" },
	} {
		t.Run(name, func(t *testing.T) {
			content, input := doc.Content, translationInput()
			change(&content, &input)
			if err := ValidateTranslationAlignment(content, input); err == nil {
				t.Fatal("invalid translation alignment accepted")
			}
		})
	}
}
