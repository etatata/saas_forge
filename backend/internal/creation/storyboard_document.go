package creation

import (
	"context"
	"crypto/sha256"
	"dianying.local/backend/internal/identity"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type StoryboardCharacter struct {
	ID        string `json:"id"`
	VersionID string `json:"versionId"`
}
type StoryboardShot struct {
	ID                string   `json:"id"`
	Title             string   `json:"title"`
	StartMs           string   `json:"startMs"`
	EndMs             string   `json:"endMs"`
	Dialogue          string   `json:"dialogue"`
	CharacterIDs      []string `json:"characterIds"`
	KeyframeVersionID *string  `json:"keyframeVersionId"`
	VoiceCharacterID  *string  `json:"voiceCharacterId"`
}
type StoryboardAudio struct {
	ID            string `json:"id"`
	FileVersionID string `json:"fileVersionId"`
	StartMs       string `json:"startMs"`
	EndMs         string `json:"endMs"`
	OffsetMs      string `json:"offsetMs"`
	Role          string `json:"role,omitempty"`
	GainMilli     *int   `json:"gainMilli,omitempty"`
	FileSHA256    string `json:"fileSha256,omitempty"`
}

func ValidStoryboardTrackID(id string) bool { return draftID.MatchString(id) }

type StoryboardContent struct {
	LicenseRegion     string                       `json:"licenseRegion"`
	SchemaVersion     int                          `json:"schemaVersion"`
	Script            string                       `json:"script"`
	DurationMs        string                       `json:"durationMs"`
	AspectRatio       string                       `json:"aspectRatio"`
	Resolution        string                       `json:"resolution"`
	Shots             []StoryboardShot             `json:"shots"`
	Characters        []StoryboardCharacter        `json:"characters"`
	AudioTracks       []StoryboardAudio            `json:"audioTracks"`
	CaptionCues       *[]StoryboardCaptionCue      `json:"captionCues,omitempty"`
	ProductionProfile *StoryboardProfileReference  `json:"productionProfile,omitempty"`
	CaptionAlignments []StoryboardCaptionAlignment `json:"captionAlignments,omitempty"`
	NativeVideoPlan   *NativeVideoPlan             `json:"nativeVideoPlan,omitempty"`
}
type StoryboardDocument struct {
	ID              string            `json:"id"`
	WorkspaceID     string            `json:"workspaceId"`
	ProjectID       string            `json:"projectId"`
	Revision        string            `json:"revision"`
	ProjectRevision string            `json:"projectRevision"`
	Confirmed       bool              `json:"confirmed"`
	Digest          string            `json:"digest"`
	Content         StoryboardContent `json:"content"`
	UpdatedAt       time.Time         `json:"updatedAt"`
}
type DocumentWrite struct {
	ExpectedRevision        string            `json:"expectedRevision"`
	ExpectedProjectRevision string            `json:"expectedProjectRevision"`
	Content                 StoryboardContent `json:"content"`
}
type DocumentConfirmation struct {
	ExpectedRevision        string `json:"expectedRevision"`
	ExpectedProjectRevision string `json:"expectedProjectRevision"`
}
type DocumentStore interface {
	ProjectStore
	ReadDocument(context.Context, string, string, bool) (StoryboardDocument, error)
	WriteDocument(context.Context, string, string, string, StoryboardDocument, int64) error
	InsertDocumentVersion(context.Context, string, string, StoryboardDocument) error
	ReadDocumentVersion(context.Context, string, string, string) (StoryboardDocument, error)
	CheckDocumentReferences(context.Context, identity.Session, string, string, StoryboardContent, bool) error
	CheckDocumentAlignmentSources(context.Context, identity.Session, string, string, StoryboardContent) error
}

type DocumentTransactions func(context.Context, identity.Session, string, func(DocumentStore) error) error

// WithDocumentTransactions binds document persistence and reference checks to
// the same authorized transaction; a basic storyboard store is not sufficient.
func (s *Service) WithDocumentTransactions(transactions DocumentTransactions) *Service {
	if s == nil {
		return nil
	}
	bound := *s
	bound.documents = transactions
	return &bound
}

func documentInteger(s string) (int64, error) {
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || n < 0 || n == math.MaxInt64 || strconv.FormatInt(n, 10) != s {
		return 0, identity.ErrInvalid
	}
	return n, nil
}

func ValidStoryboardRevision(revision string) bool {
	n, err := documentInteger(revision)
	return err == nil && n > 0
}

func documentText(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && !containsInputControl(s)
}

// ValidateStoryboardContent checks integer millisecond timelines and internal dependencies.
func ValidateStoryboardContent(c StoryboardContent) (string, error) {
	total, e := documentInteger(c.DurationMs)
	if len(c.LicenseRegion) != 2 || c.LicenseRegion[0] < 'A' || c.LicenseRegion[0] > 'Z' || c.LicenseRegion[1] < 'A' || c.LicenseRegion[1] > 'Z' {
		return "", identity.ErrInvalid
	}
	if e != nil || total < 1 || total > 600000 || (c.SchemaVersion != 1 && c.SchemaVersion != 2) || !documentText(c.Script, 16000) || strings.TrimSpace(c.Script) == "" || len(c.Shots) < 1 || len(c.Shots) > 200 || len(c.Characters) > 32 || len(c.AudioTracks) > 32 || c.Shots == nil || c.Characters == nil || c.AudioTracks == nil {
		return "", identity.ErrInvalid
	}
	switch c.AspectRatio {
	case "9:16", "16:9", "1:1":
	default:
		return "", identity.ErrInvalid
	}
	switch c.Resolution {
	case "720p", "1080p":
	default:
		return "", identity.ErrInvalid
	}
	characters := map[string]bool{}
	for _, r := range c.Characters {
		if !projectID.MatchString(r.ID) || !projectID.MatchString(r.VersionID) || characters[r.ID] {
			return "", identity.ErrInvalid
		}
		characters[r.ID] = true
	}
	seen := map[string]bool{}
	end := int64(0)
	for _, shot := range c.Shots {
		start, e1 := documentInteger(shot.StartMs)
		next, e2 := documentInteger(shot.EndMs)
		if !draftID.MatchString(shot.ID) || seen[shot.ID] || !documentText(shot.Title, 200) || strings.TrimSpace(shot.Title) == "" || !documentText(shot.Dialogue, 4000) || e1 != nil || e2 != nil || start != end || next <= start || next > total || shot.CharacterIDs == nil || len(shot.CharacterIDs) > 32 {
			return "", identity.ErrInvalid
		}
		seen[shot.ID] = true
		end = next
		selected := map[string]bool{}
		for _, id := range shot.CharacterIDs {
			if !characters[id] || selected[id] {
				return "", identity.ErrInvalid
			}
			selected[id] = true
		}
		if shot.VoiceCharacterID != nil && !selected[*shot.VoiceCharacterID] {
			return "", identity.ErrInvalid
		}
		if shot.KeyframeVersionID != nil && !projectID.MatchString(*shot.KeyframeVersionID) {
			return "", identity.ErrInvalid
		}
	}
	if end != total {
		return "", identity.ErrInvalid
	}
	seen = map[string]bool{}
	for _, a := range c.AudioTracks {
		start, e1 := documentInteger(a.StartMs)
		end, e2 := documentInteger(a.EndMs)
		offset, e3 := documentInteger(a.OffsetMs)
		if !ValidStoryboardTrackID(a.ID) || seen[a.ID] || !projectID.MatchString(a.FileVersionID) || e1 != nil || e2 != nil || e3 != nil || end <= start || end > total || offset > 600000 {
			return "", identity.ErrInvalid
		}
		seen[a.ID] = true
	}
	if e := validateStoryboardTimeline(c, total); e != nil {
		return "", e
	}
	if e := validateNativeVideoPlan(c); e != nil {
		return "", e
	}
	raw, e := json.Marshal(c)
	if e != nil || len(raw) > 256<<10 {
		return "", identity.ErrInvalid
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func (s *Service) withDocument(ctx context.Context, session identity.Session, wid, project string, fn func(DocumentStore, int64) error) error {
	if !projectID.MatchString(project) {
		return identity.ErrInvalid
	}
	if s == nil || s.documents == nil {
		return ErrUnavailable
	}
	return s.documents(ctx, session, wid, func(store DocumentStore) error {
		_, rev, e := s.LoadProject(ctx, store, wid, project, true)
		if e != nil {
			return e
		}
		return fn(store, rev)
	})
}
func (s *Service) GetDocument(ctx context.Context, session identity.Session, wid, project string) (StoryboardDocument, error) {
	var out StoryboardDocument
	e := s.withDocument(ctx, session, wid, project, func(store DocumentStore, _ int64) error {
		var e error
		out, e = store.ReadDocument(ctx, wid, project, false)
		return e
	})
	return out, e
}
func (s *Service) GetDocumentVersion(ctx context.Context, session identity.Session, wid, project, revision string) (StoryboardDocument, error) {
	var out StoryboardDocument
	if !ValidStoryboardRevision(revision) {
		return out, identity.ErrInvalid
	}
	e := s.withDocument(ctx, session, wid, project, func(store DocumentStore, _ int64) error {
		var e error
		out, e = store.ReadDocumentVersion(ctx, wid, project, revision)
		return e
	})
	return out, e
}
func (s *Service) SaveDocument(ctx context.Context, session identity.Session, wid, project string, in DocumentWrite) (StoryboardDocument, error) {
	var out StoryboardDocument
	_, e := documentInteger(in.ExpectedRevision)
	if e != nil {
		return out, e
	}
	_, e = documentInteger(in.ExpectedProjectRevision)
	if e != nil {
		return out, e
	}
	digest, e := ValidateStoryboardContent(in.Content)
	if e != nil {
		return out, e
	}
	e = s.withDocument(ctx, session, wid, project, func(store DocumentStore, current int64) error {
		var err error
		out, err = s.saveDocumentTx(ctx, store, session, wid, project, in, current, digest)
		return err
	})
	if e != nil {
		return StoryboardDocument{}, e
	}
	return out, nil
}

func (s *Service) saveDocumentTx(ctx context.Context, store DocumentStore, session identity.Session, wid, project string, in DocumentWrite, current int64, digest string) (StoryboardDocument, error) {
	expected, e1 := documentInteger(in.ExpectedRevision)
	revision, e2 := documentInteger(in.ExpectedProjectRevision)
	if e1 != nil || e2 != nil {
		return StoryboardDocument{}, identity.ErrInvalid
	}
	if current != revision {
		return StoryboardDocument{}, identity.ErrConflict
	}
	old, err := store.ReadDocument(ctx, wid, project, true)
	if errors.Is(err, identity.ErrNotFound) {
		if expected != 0 {
			return StoryboardDocument{}, identity.ErrConflict
		}
		old = StoryboardDocument{ID: identity.NewID(), WorkspaceID: wid, ProjectID: project, Revision: "0"}
	} else if err != nil {
		return StoryboardDocument{}, err
	}
	if old.Revision != in.ExpectedRevision {
		return StoryboardDocument{}, identity.ErrConflict
	}
	if err = store.CheckDocumentReferences(ctx, session, wid, project, in.Content, false); err != nil {
		return StoryboardDocument{}, err
	}
	out := StoryboardDocument{ID: old.ID, WorkspaceID: wid, ProjectID: project, Revision: strconv.FormatInt(expected+1, 10), ProjectRevision: in.ExpectedProjectRevision, Content: in.Content, Digest: digest, UpdatedAt: s.now().UTC().Truncate(time.Microsecond)}
	if err = store.WriteDocument(ctx, wid, project, session.UserID, out, expected); err != nil {
		return StoryboardDocument{}, err
	}
	if err = store.InsertDocumentVersion(ctx, wid, project, out); err != nil {
		return StoryboardDocument{}, err
	}
	return out, nil
}
func (s *Service) ConfirmDocument(ctx context.Context, session identity.Session, wid, project string, in DocumentConfirmation) (StoryboardDocument, error) {
	var out StoryboardDocument
	if n, e := documentInteger(in.ExpectedRevision); e != nil || n == 0 {
		return out, identity.ErrInvalid
	}
	if _, e := documentInteger(in.ExpectedProjectRevision); e != nil {
		return out, e
	}
	e := s.withDocument(ctx, session, wid, project, func(store DocumentStore, current int64) error {
		row, e := store.ReadDocument(ctx, wid, project, true)
		if e != nil {
			return e
		}
		if row.Revision != in.ExpectedRevision || row.ProjectRevision != in.ExpectedProjectRevision || strconv.FormatInt(current, 10) != row.ProjectRevision {
			return identity.ErrConflict
		}
		digest, e := ValidateStoryboardContent(row.Content)
		if e != nil || digest != row.Digest {
			return identity.ErrConflict
		}
		if e = store.CheckDocumentReferences(ctx, session, wid, project, row.Content, true); e != nil {
			return e
		}
		if row.Confirmed {
			out = row
			return nil
		}
		if e = RequireNarrationAlignments(row.Content); e != nil {
			return e
		}
		row.Confirmed = true
		row.UpdatedAt = s.now().UTC().Truncate(time.Microsecond)
		n, _ := documentInteger(row.Revision)
		if e = store.WriteDocument(ctx, wid, project, session.UserID, row, n); e != nil {
			return e
		}
		if e = store.InsertDocumentVersion(ctx, wid, project, row); e != nil {
			return e
		}
		out = row
		return nil
	})
	if e != nil {
		return StoryboardDocument{}, e
	}
	return out, nil
}
