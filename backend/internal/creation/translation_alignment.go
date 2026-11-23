package creation

import (
	"strings"

	"dianying.local/backend/internal/identity"
)

// TranslationAlignmentInput contains reviewed translation text and measured
// source-file timestamps. It carries no provider request or audio bytes.
type TranslationAlignmentInput struct {
	SourceLanguage           string              `json:"sourceLanguage"`
	TargetLanguage           string              `json:"targetLanguage"`
	SupportedTargetLanguages []string            `json:"supportedTargetLanguages"`
	TrackID                  string              `json:"trackId"`
	SourceTranscript         string              `json:"sourceTranscript"`
	Sentences                []NarrationSentence `json:"sentences"`
}

// ValidateTranslationAlignment validates the smallest M2 translation fact
// boundary. The source narration must be exact, target language must come
// from the server's supported snapshot, and every translated sentence stays
// within the exact narration track using its supplied timestamps.
func ValidateTranslationAlignment(content StoryboardContent, in TranslationAlignmentInput) error {
	if in.SourceLanguage != "zh-CN" || in.TargetLanguage == "" || in.TargetLanguage == in.SourceLanguage || len(in.SupportedTargetLanguages) == 0 {
		return identity.ErrInvalid
	}
	supported := false
	for _, language := range in.SupportedTargetLanguages {
		if language == in.TargetLanguage {
			supported = true
			break
		}
	}
	if !supported || len(in.Sentences) == 0 || len(in.Sentences) > 1000 || !documentText(in.SourceTranscript, 16000) || strings.TrimSpace(in.SourceTranscript) == "" {
		return identity.ErrInvalid
	}
	track, found := narrationTrack(content, in.TrackID)
	if !found || narrationWords(content, track) != in.SourceTranscript {
		return identity.ErrConflict
	}
	offset, err := documentInteger(track.OffsetMs)
	if err != nil {
		return identity.ErrInvalid
	}
	start, err := documentInteger(track.StartMs)
	if err != nil {
		return identity.ErrInvalid
	}
	end, err := documentInteger(track.EndMs)
	if err != nil {
		return identity.ErrInvalid
	}
	previous := offset
	for _, sentence := range in.Sentences {
		sentenceStart, startErr := documentInteger(sentence.StartMs)
		sentenceEnd, endErr := documentInteger(sentence.EndMs)
		if startErr != nil || endErr != nil || sentenceStart < previous || sentenceEnd <= sentenceStart || sentenceEnd > offset+end-start || !documentText(sentence.Text, 1000) || strings.TrimSpace(sentence.Text) == "" {
			return identity.ErrInvalid
		}
		previous = sentenceEnd
	}
	return nil
}
