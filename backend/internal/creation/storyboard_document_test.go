package creation

import (
	"context"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"testing"
)

func documentFixture() StoryboardContent {
	return StoryboardContent{LicenseRegion: "CN", SchemaVersion: 1, Script: "商品展示", DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", Characters: []StoryboardCharacter{}, AudioTracks: []StoryboardAudio{}, Shots: []StoryboardShot{{ID: "a", Title: "开场", StartMs: "0", EndMs: "3000", Dialogue: "新品", CharacterIDs: []string{}}, {ID: "b", Title: "结尾", StartMs: "3000", EndMs: "6000", Dialogue: "欢迎到店", CharacterIDs: []string{}}}}
}
func TestStoryboardContentRejectsBrokenTimelineAndReferences(t *testing.T) {
	tests := []struct {
		name   string
		change func(*StoryboardContent)
	}{
		{"gap", func(c *StoryboardContent) { c.Shots[1].StartMs = "3001" }},
		{"overlap", func(c *StoryboardContent) { c.Shots[1].StartMs = "2999" }},
		{"wrong total", func(c *StoryboardContent) { c.DurationMs = "6001" }},
		{"duplicate shot", func(c *StoryboardContent) { c.Shots[1].ID = "a" }},
		{"unknown character", func(c *StoryboardContent) { c.Shots[0].CharacterIDs = []string{"missing"} }},
		{"noncanonical time", func(c *StoryboardContent) { c.Shots[0].StartMs = "00" }},
		{"unknown voice", func(c *StoryboardContent) { v := "missing"; c.Shots[0].VoiceCharacterID = &v }},
		{"track outside timeline", func(c *StoryboardContent) {
			c.AudioTracks = []StoryboardAudio{{ID: "music", FileVersionID: identity.NewID(), StartMs: "0", EndMs: "6001", OffsetMs: "0"}}
		}},
	}
	if _, err := ValidateStoryboardContent(documentFixture()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := documentFixture()
			tc.change(&c)
			if _, err := ValidateStoryboardContent(c); !errors.Is(err, identity.ErrInvalid) {
				t.Fatalf("invalid document accepted: %v", err)
			}
		})
	}
}

type documentMemory struct {
	*projectMemory
	current      *StoryboardDocument
	versions     map[string]StoryboardDocument
	referenceErr error
}

func (m *documentMemory) ReadDocument(_ context.Context, _, _ string, _ bool) (StoryboardDocument, error) {
	if m.current == nil {
		return StoryboardDocument{}, identity.ErrNotFound
	}
	return *m.current, nil
}
func (m *documentMemory) WriteDocument(_ context.Context, _, _, _ string, d StoryboardDocument, _ int64) error {
	raw, _ := json.Marshal(d)
	var copy StoryboardDocument
	_ = json.Unmarshal(raw, &copy)
	m.current = &copy
	return nil
}
func (m *documentMemory) InsertDocumentVersion(_ context.Context, _, _ string, d StoryboardDocument) error {
	m.versions[d.Revision] = d
	return nil
}
func (m *documentMemory) ReadDocumentVersion(_ context.Context, _, _, revision string) (StoryboardDocument, error) {
	v, ok := m.versions[revision]
	if !ok {
		return v, identity.ErrNotFound
	}
	return v, nil
}
func (m *documentMemory) CheckDocumentReferences(context.Context, identity.Session, string, string, StoryboardContent, bool) error {
	return m.referenceErr
}
func (m *documentMemory) CheckDocumentAlignmentSources(context.Context, identity.Session, string, string, StoryboardContent) error {
	return m.referenceErr
}

func TestDocumentConfirmationReferenceFailureLeavesRevisionUnchanged(t *testing.T) {
	_, base := memoryProjectService()
	project := identity.NewID()
	base.projects["space:"+project] = ProjectFact{Revision: 4}
	m := &documentMemory{projectMemory: base, versions: map[string]StoryboardDocument{}}
	s := New(nil, nil).WithDocumentTransactions(func(_ context.Context, _ identity.Session, _ string, fn func(DocumentStore) error) error {
		return fn(m)
	})
	ctx := context.Background()
	d, err := s.SaveDocument(ctx, identity.Session{}, "space", project, DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "4", Content: documentFixture()})
	if err != nil {
		t.Fatal(err)
	}
	for _, failure := range []error{identity.ErrForbidden, errors.New("reference lookup failed")} {
		m.referenceErr = failure
		_, err = s.ConfirmDocument(ctx, identity.Session{}, "space", project, DocumentConfirmation{ExpectedRevision: d.Revision, ExpectedProjectRevision: "4"})
		if !errors.Is(err, failure) || m.current.Confirmed || m.current.Revision != "1" || len(m.versions) != 1 || m.versions["1"].Confirmed {
			t.Fatal("reference failure changed confirmation", err, m.current, m.versions)
		}
	}
}

func TestDocumentRequiresExplicitTransactionCapability(t *testing.T) {
	_, base := memoryProjectService()
	project := identity.NewID()
	base.projects["space:"+project] = ProjectFact{Revision: 4}
	m := &documentMemory{projectMemory: base, current: &StoryboardDocument{ID: identity.NewID(), Revision: "1"}}
	entered := false
	s := New(func(_ context.Context, _ identity.Session, _ string, fn func(StoryboardStore) error) error {
		entered = true
		return fn(m)
	}, nil)
	if _, err := s.GetDocument(context.Background(), identity.Session{}, "space", project); !errors.Is(err, ErrUnavailable) || entered {
		t.Fatal("implicit document capability entered a transaction", err, entered)
	}
}
func TestStoryboardDocumentSharedRevisionsAndExplicitConfirmation(t *testing.T) {
	ctx := context.Background()
	_, base := memoryProjectService()
	project := identity.NewID()
	base.projects["space:"+project] = ProjectFact{Revision: 4}
	m := &documentMemory{projectMemory: base, versions: map[string]StoryboardDocument{}}
	s := New(func(_ context.Context, _ identity.Session, _ string, fn func(StoryboardStore) error) error {
		return fn(m)
	}, nil).WithDocumentTransactions(func(_ context.Context, _ identity.Session, _ string, fn func(DocumentStore) error) error {
		return fn(m)
	})
	alice := identity.Session{UserID: "alice", IdentityDomain: identity.Merchant}
	bob := identity.Session{UserID: "bob", IdentityDomain: identity.Merchant}
	d, err := s.SaveDocument(ctx, alice, "space", project, DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "4", Content: documentFixture()})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.GetDocument(ctx, bob, "space", project)
	if err != nil || other.ID != d.ID {
		t.Fatal("members did not share document", other, err)
	}
	in := DocumentWrite{ExpectedRevision: "1", ExpectedProjectRevision: "4", Content: documentFixture()}
	in.Content.Script = "另一成员修改"
	d, err = s.SaveDocument(ctx, bob, "space", project, in)
	if err != nil || d.Revision != "2" {
		t.Fatal(d, err)
	}
	if _, err = s.ConfirmDocument(ctx, alice, "space", project, DocumentConfirmation{ExpectedRevision: "1", ExpectedProjectRevision: "4"}); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("confirmed unseen revision", err)
	}
	d, err = s.ConfirmDocument(ctx, bob, "space", project, DocumentConfirmation{ExpectedRevision: "2", ExpectedProjectRevision: "4"})
	if err != nil || !d.Confirmed {
		t.Fatal(d, err)
	}
	in.ExpectedRevision = "2"
	in.Content.Script = "新创意"
	d, err = s.SaveDocument(ctx, alice, "space", project, in)
	if err != nil || d.Revision != "3" || d.Confirmed {
		t.Fatal(d, err)
	}
	frozen, err := s.GetDocumentVersion(ctx, bob, "space", project, "2")
	if err != nil || !frozen.Confirmed || frozen.Content.Script != "另一成员修改" {
		t.Fatal("confirmed input overwritten", frozen, err)
	}
	if _, err = s.SaveDocument(ctx, bob, "space", project, in); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale edit accepted", err)
	}
	base.projects["space:"+project] = ProjectFact{Revision: 5}
	if _, err = s.ConfirmDocument(ctx, alice, "space", project, DocumentConfirmation{ExpectedRevision: "3", ExpectedProjectRevision: "4"}); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale project accepted", err)
	}
}
