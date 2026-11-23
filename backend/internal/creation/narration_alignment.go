package creation

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"dianying.local/backend/internal/identity"
)

func (s *Service) PreviewNarrationAlignment(ctx context.Context, session identity.Session, wid, project string, in NarrationAlignmentInput) (NarrationAlignmentCandidate, error) {
	var out NarrationAlignmentCandidate
	err := s.withDocument(ctx, session, wid, project, func(store DocumentStore, current int64) error {
		if strconv.FormatInt(current, 10) != in.ExpectedProjectRevision {
			return identity.ErrConflict
		}
		doc, err := store.ReadDocument(ctx, wid, project, false)
		if err != nil {
			return err
		}
		if err = store.CheckDocumentAlignmentSources(ctx, session, wid, project, doc.Content); err != nil {
			return err
		}
		out, err = BuildNarrationAlignment(doc, in)
		return err
	})
	if err != nil {
		return NarrationAlignmentCandidate{}, err
	}
	return out, nil
}
func (s *Service) AdoptNarrationAlignment(ctx context.Context, session identity.Session, wid, project string, candidate NarrationAlignmentCandidate) (StoryboardDocument, error) {
	var out StoryboardDocument
	revision, err := documentInteger(candidate.Input.ExpectedRevision)
	if err != nil || revision == 0 {
		return out, identity.ErrInvalid
	}
	err = s.withDocument(ctx, session, wid, project, func(store DocumentStore, current int64) error {
		base, err := store.ReadDocumentVersion(ctx, wid, project, candidate.Input.ExpectedRevision)
		if err != nil {
			return err
		}
		if err = store.CheckDocumentAlignmentSources(ctx, session, wid, project, base.Content); err != nil {
			return err
		}
		content, err := ApplyNarrationAlignment(base, candidate)
		if err != nil {
			return err
		}
		digest, err := ValidateStoryboardContent(content)
		if err != nil {
			return err
		}
		head, err := store.ReadDocument(ctx, wid, project, true)
		if err != nil {
			return err
		}
		if head.Revision != base.Revision {
			original, err := store.ReadDocumentVersion(ctx, wid, project, strconv.FormatInt(revision+1, 10))
			if err != nil && !errors.Is(err, identity.ErrNotFound) {
				return err
			}
			if err != nil || original.Digest != digest || original.ProjectRevision != candidate.Input.ExpectedProjectRevision {
				return identity.ErrConflict
			}
			out = original
			return nil
		}
		if strconv.FormatInt(current, 10) != candidate.Input.ExpectedProjectRevision {
			return identity.ErrConflict
		}
		out, err = s.saveDocumentTx(ctx, store, session, wid, project, DocumentWrite{ExpectedRevision: base.Revision, ExpectedProjectRevision: candidate.Input.ExpectedProjectRevision, Content: content}, current, digest)
		if err != nil {
			return err
		}
		return store.CheckDocumentAlignmentSources(ctx, session, wid, project, content)
	})
	if err != nil {
		return StoryboardDocument{}, err
	}
	return out, nil
}

type NarrationSentence struct {
	StartMs string `json:"startMs"`
	EndMs   string `json:"endMs"`
	Text    string `json:"text"`
}
type NarrationAlignmentInput struct {
	ExpectedRevision        string              `json:"expectedRevision"`
	ExpectedProjectRevision string              `json:"expectedProjectRevision"`
	TrackID                 string              `json:"trackId"`
	Transcript              string              `json:"transcript"`
	Method                  string              `json:"method"`
	Sentences               []NarrationSentence `json:"sentences"`
}
type NarrationAlignmentCandidate struct {
	DocumentID    string                  `json:"documentId"`
	WorkspaceID   string                  `json:"workspaceId"`
	ProjectID     string                  `json:"projectId"`
	Input         NarrationAlignmentInput `json:"input"`
	SourceDigest  string                  `json:"sourceDigest"`
	FileVersionID string                  `json:"fileVersionId"`
	FileSHA256    string                  `json:"fileSha256"`
	OffsetMs      string                  `json:"offsetMs"`
	StartMs       string                  `json:"startMs"`
	EndMs         string                  `json:"endMs"`
	CaptionCues   []StoryboardCaptionCue  `json:"captionCues"`
	Digest        string                  `json:"digest"`
}

type StoryboardCaptionAlignment struct {
	TrackID          string `json:"trackId"`
	SourceRevision   string `json:"sourceRevision"`
	SourceDigest     string `json:"sourceDigest"`
	FileVersionID    string `json:"fileVersionId"`
	FileSHA256       string `json:"fileSha256"`
	OffsetMs         string `json:"offsetMs"`
	StartMs          string `json:"startMs"`
	EndMs            string `json:"endMs"`
	Method           string `json:"method"`
	TranscriptDigest string `json:"transcriptDigest"`
	CueDigest        string `json:"cueDigest"`
	CandidateDigest  string `json:"candidateDigest"`
}

func narrationTrack(c StoryboardContent, id string) (StoryboardAudio, bool) {
	for _, track := range c.AudioTracks {
		if track.ID == id && track.Role == "narration" {
			return track, true
		}
	}
	return StoryboardAudio{}, false
}
func narrationWords(c StoryboardContent, track StoryboardAudio) string {
	start, _ := documentInteger(track.StartMs)
	end, _ := documentInteger(track.EndMs)
	var words strings.Builder
	for _, shot := range c.Shots {
		a, _ := documentInteger(shot.StartMs)
		b, _ := documentInteger(shot.EndMs)
		if a < end && start < b {
			words.WriteString(shot.Dialogue)
		}
	}
	return words.String()
}
func narrationCues(c StoryboardContent, id string) []StoryboardCaptionCue {
	out := []StoryboardCaptionCue{}
	if c.CaptionCues != nil {
		for _, cue := range *c.CaptionCues {
			if cue.AudioTrackID == id {
				out = append(out, cue)
			}
		}
	}
	return out
}
func alignmentMethod(method string) bool {
	return method == "imported_timestamps" || method == "manual_correction"
}

// Timestamps are actual source-file milliseconds supplied and reviewed by the
// caller. No word-count timing, audio inference, stretching or I/O occurs here.
func BuildNarrationAlignment(doc StoryboardDocument, in NarrationAlignmentInput) (NarrationAlignmentCandidate, error) {
	var out NarrationAlignmentCandidate
	digest, err := ValidateStoryboardContent(doc.Content)
	if err != nil || doc.Content.SchemaVersion != 2 || digest != doc.Digest || in.ExpectedRevision != doc.Revision || in.ExpectedProjectRevision != doc.ProjectRevision {
		return out, identity.ErrConflict
	}
	if !alignmentMethod(in.Method) || len(in.Sentences) < 1 || len(in.Sentences) > 1000 || !documentText(in.Transcript, 16000) || strings.TrimSpace(in.Transcript) == "" {
		return out, identity.ErrInvalid
	}
	track, found := narrationTrack(doc.Content, in.TrackID)
	if !found || narrationWords(doc.Content, track) != in.Transcript {
		return out, identity.ErrConflict
	}
	offset, _ := documentInteger(track.OffsetMs)
	at, _ := documentInteger(track.StartMs)
	end, _ := documentInteger(track.EndMs)
	previous := offset
	cues := []StoryboardCaptionCue{}
	var words strings.Builder
	for i, sentence := range in.Sentences {
		start, e1 := documentInteger(sentence.StartMs)
		stop, e2 := documentInteger(sentence.EndMs)
		if e1 != nil || e2 != nil || start < previous || stop <= start || stop > offset+end-at || !documentText(sentence.Text, 1000) || strings.TrimSpace(sentence.Text) == "" {
			return out, identity.ErrInvalid
		}
		words.WriteString(sentence.Text)
		cues = append(cues, StoryboardCaptionCue{ID: "aligned-" + shotDigest(track.ID) + "-" + strconv.Itoa(i), AudioTrackID: track.ID, StartMs: strconv.FormatInt(at+start-offset, 10), EndMs: strconv.FormatInt(at+stop-offset, 10), Text: sentence.Text})
		previous = stop
	}
	if words.String() != in.Transcript {
		return out, identity.ErrConflict
	}
	in.Sentences = append([]NarrationSentence(nil), in.Sentences...)
	out = NarrationAlignmentCandidate{DocumentID: doc.ID, WorkspaceID: doc.WorkspaceID, ProjectID: doc.ProjectID, Input: in, SourceDigest: doc.Digest, FileVersionID: track.FileVersionID, FileSHA256: track.FileSHA256, OffsetMs: track.OffsetMs, StartMs: track.StartMs, EndMs: track.EndMs, CaptionCues: cues}
	out.Digest = shotDigest(out)
	return out, nil
}

func alignmentFact(doc StoryboardDocument, candidate NarrationAlignmentCandidate) StoryboardCaptionAlignment {
	return StoryboardCaptionAlignment{TrackID: candidate.Input.TrackID, SourceRevision: doc.Revision, SourceDigest: doc.Digest, FileVersionID: candidate.FileVersionID, FileSHA256: candidate.FileSHA256, OffsetMs: candidate.OffsetMs, StartMs: candidate.StartMs, EndMs: candidate.EndMs, Method: candidate.Input.Method, TranscriptDigest: shotDigest(candidate.Input.Transcript), CueDigest: shotDigest(candidate.CaptionCues), CandidateDigest: candidate.Digest}
}

// Apply only builds a new unconfirmed content value; the service persists it in
// the original authorized transaction with the normal revision/license checks.
func ApplyNarrationAlignment(doc StoryboardDocument, candidate NarrationAlignmentCandidate) (StoryboardContent, error) {
	rebuilt, err := BuildNarrationAlignment(doc, candidate.Input)
	if err != nil || !reflect.DeepEqual(rebuilt, candidate) {
		return StoryboardContent{}, identity.ErrConflict
	}
	raw, _ := json.Marshal(doc.Content)
	var out StoryboardContent
	if err = json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	cues := []StoryboardCaptionCue{}
	for _, cue := range *out.CaptionCues {
		if cue.AudioTrackID != candidate.Input.TrackID {
			cues = append(cues, cue)
		}
	}
	cues = append(cues, candidate.CaptionCues...)
	sort.Slice(cues, func(i, j int) bool {
		a, _ := documentInteger(cues[i].StartMs)
		b, _ := documentInteger(cues[j].StartMs)
		if a == b {
			return cues[i].ID < cues[j].ID
		}
		return a < b
	})
	out.CaptionCues = &cues
	facts := []StoryboardCaptionAlignment{}
	for _, fact := range out.CaptionAlignments {
		if fact.TrackID != candidate.Input.TrackID {
			facts = append(facts, fact)
		}
	}
	out.CaptionAlignments = append(facts, alignmentFact(doc, candidate))
	// This is derived from the complete source digest. Correcting cues creates
	// a new source and requires explicit native planning again; history is intact.
	out.NativeVideoPlan = nil
	if _, err = ValidateStoryboardContent(out); err != nil {
		return StoryboardContent{}, err
	}
	return out, nil
}

func validateNarrationAlignmentEvidence(c StoryboardContent) error {
	if len(c.CaptionAlignments) > 32 {
		return identity.ErrInvalid
	}
	seen := map[string]bool{}
	for _, fact := range c.CaptionAlignments {
		track, found := narrationTrack(c, fact.TrackID)
		n, err := documentInteger(fact.SourceRevision)
		if !found || seen[fact.TrackID] || err != nil || n == 0 || !alignmentMethod(fact.Method) || !storyboardSHA(fact.SourceDigest) || !storyboardSHA(fact.CandidateDigest) || fact.FileVersionID != track.FileVersionID || fact.FileSHA256 != track.FileSHA256 || fact.OffsetMs != track.OffsetMs || fact.StartMs != track.StartMs || fact.EndMs != track.EndMs || fact.TranscriptDigest != shotDigest(narrationWords(c, track)) || fact.CueDigest != shotDigest(narrationCues(c, track.ID)) {
			return identity.ErrConflict
		}
		seen[fact.TrackID] = true
	}
	return nil
}

func RequireNarrationAlignments(c StoryboardContent) error {
	if c.SchemaVersion != 2 {
		return nil
	}
	if err := validateNarrationAlignmentEvidence(c); err != nil {
		return err
	}
	for _, track := range c.AudioTracks {
		if track.Role != "narration" {
			continue
		}
		found := false
		for _, fact := range c.CaptionAlignments {
			if fact.TrackID == track.ID {
				found = true
			}
		}
		if !found {
			return identity.ErrConflict
		}
	}
	return nil
}

// VerifyNarrationAlignmentSource proves the source document actually existed.
// Merely supplying internally consistent hashes is not provenance.
func VerifyNarrationAlignmentSource(base StoryboardDocument, c StoryboardContent, fact StoryboardCaptionAlignment) error {
	track, found := narrationTrack(c, fact.TrackID)
	if !found || base.Revision != fact.SourceRevision || base.Digest != fact.SourceDigest {
		return identity.ErrConflict
	}
	offset, _ := documentInteger(track.OffsetMs)
	at, _ := documentInteger(track.StartMs)
	in := NarrationAlignmentInput{ExpectedRevision: base.Revision, ExpectedProjectRevision: base.ProjectRevision, TrackID: track.ID, Transcript: narrationWords(c, track), Method: fact.Method, Sentences: []NarrationSentence{}}
	for _, cue := range narrationCues(c, track.ID) {
		start, _ := documentInteger(cue.StartMs)
		end, _ := documentInteger(cue.EndMs)
		in.Sentences = append(in.Sentences, NarrationSentence{StartMs: strconv.FormatInt(offset+start-at, 10), EndMs: strconv.FormatInt(offset+end-at, 10), Text: cue.Text})
	}
	candidate, err := BuildNarrationAlignment(base, in)
	if err != nil || alignmentFact(base, candidate) != fact || !reflect.DeepEqual(candidate.CaptionCues, narrationCues(c, track.ID)) {
		return identity.ErrConflict
	}
	return nil
}
