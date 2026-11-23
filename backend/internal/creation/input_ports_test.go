package creation

import (
	"context"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/identity"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

type inputMemory struct {
	InputStore
	rows map[string]StoredInput
	file InputFileFact
}

func (m *inputMemory) ReadInput(_ context.Context, wid, uid, id string, _ bool) (StoredInput, error) {
	row, ok := m.rows[wid+":"+uid+":"+id]
	if !ok {
		return StoredInput{}, identity.ErrNotFound
	}
	return row, nil
}
func (m *inputMemory) WriteInput(_ context.Context, wid, uid, id, mode string, current int64, at time.Time, body []byte) error {
	m.rows[wid+":"+uid+":"+id] = StoredInput{Metadata: InputDraftMetadata{ID: id, WorkspaceID: wid, IdentityDomain: "merchant", Mode: mode, Revision: strconv.FormatInt(current+1, 10), SchemaVersion: 1, UpdatedAt: at}, Ciphertext: append([]byte(nil), body...)}
	return nil
}
func (m *inputMemory) ReadSkill(context.Context, string) (catalog.DraftSkill, error) {
	return catalog.DraftSkill{Available: true}, nil
}
func (m *inputMemory) ReadAttachment(context.Context, string, string) (InputFileFact, error) {
	return m.file, nil
}
func memoryInputService(t *testing.T) (*Service, *inputMemory) {
	t.Helper()
	m := &inputMemory{rows: map[string]StoredInput{}}
	s, err := New(nil, func() time.Time { return time.Date(2026, 11, 11, 1, 0, 0, 0, time.UTC) }).WithInputConfig([]byte(strings.Repeat("K", 32)), InputPorts{Within: func(_ context.Context, _ identity.Session, _ string, fn func(InputStore) error) error { return fn(m) }})
	if err != nil {
		t.Fatal(err)
	}
	return s, m
}
func TestInputDomainPersistsCiphertextAndRejectsStaleRevisionWithoutDatabase(t *testing.T) {
	s, m := memoryInputService(t)
	ctx := context.Background()
	session := identity.Session{UserID: "actor", IdentityDomain: identity.Merchant}
	draft, err := s.SaveInput(ctx, session, "space", "draft", InputWrite{ExpectedRevision: "0", Mode: "guided", Content: InputContent{Prompt: "合成私有正文"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(m.rows["space:actor:draft"].Ciphertext), "合成私有正文") {
		t.Fatal("plaintext persisted")
	}
	if _, err := s.SaveInput(ctx, session, "space", "draft", InputWrite{ExpectedRevision: "0", Mode: "advanced", Content: InputContent{Prompt: "冲突正文"}}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale write accepted: %v", err)
	}
	got, err := s.GetInput(ctx, session, "space", "draft")
	if err != nil || got.Content.Prompt != draft.Content.Prompt || got.Revision != "1" {
		t.Fatalf("restore: %+v %v", got, err)
	}
	if _, err := s.GetInput(ctx, session, "other-space", "draft"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("cross-space input: %v", err)
	}
	if _, err := s.ResolveInputSource(ctx, m, session, "space", "draft", "2", true); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale admission source accepted: %v", err)
	}
}
func TestInputDomainEvaluatesExactAttachmentVersionAndState(t *testing.T) {
	s, m := memoryInputService(t)
	ctx := context.Background()
	session := identity.Session{UserID: "actor", IdentityDomain: identity.Merchant}
	version, upload, id := "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222", "33333333-3333-3333-3333-333333333333"
	_, err := s.SaveInput(ctx, session, "space", "draft", InputWrite{ExpectedRevision: "0", Mode: "guided", Content: InputContent{Prompt: "营销", Attachments: []InputAttachment{{ID: id, Name: "候选图片", UploadID: &upload, FileVersionID: &version}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		state, version string
		want           bool
	}{{"ready", version, true}, {"ready", upload, false}, {"uploaded", version, false}, {"failed", version, false}} {
		m.file = InputFileFact{VersionID: tt.version, State: tt.state, Name: "服务端名称"}
		summary, err := s.SummarizeInput(ctx, session, "space", "draft", "1")
		if err != nil || summary.InputReady != tt.want {
			t.Fatalf("state %s version %s: %+v %v", tt.state, tt.version, summary, err)
		}
		if summary.GenerationAllowed {
			t.Fatal("summary authorized generation")
		}
	}
}

func TestInputDomainDoesNotExposeMetadataMarkerAsLegacyBody(t *testing.T) {
	s, m := memoryInputService(t)
	session := identity.Session{UserID: "actor", IdentityDomain: identity.Merchant}
	ctx := context.Background()
	if _, err := s.SaveInput(ctx, session, "space", "draft", InputWrite{ExpectedRevision: "0", Mode: "guided", Content: InputContent{Prompt: "营销"}}); err != nil {
		t.Fatal(err)
	}
	row := m.rows["space:actor:draft"]
	row.LegacyContent = []byte(`{"privateBody":true}`)
	m.rows["space:actor:draft"] = row
	out, err := s.GetInput(ctx, session, "space", "draft")
	if err != nil || len(out.LegacyContent) != 0 {
		t.Fatalf("private draft exposed legacy body marker: %s %v", out.LegacyContent, err)
	}
}
