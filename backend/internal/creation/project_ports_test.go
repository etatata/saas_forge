package creation

import (
	"context"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"testing"
)

type projectMemory struct {
	StoryboardStore
	projects map[string]ProjectFact
	receipts map[string]ProjectReceipt
	boards   map[string]StoredStoryboard
	history  []StoredStoryboard
}

func (m *projectMemory) ReadProject(_ context.Context, wid, id string, _ bool) (ProjectFact, error) {
	row, ok := m.projects[wid+":"+id]
	if !ok {
		return row, identity.ErrNotFound
	}
	return row, nil
}
func (m *projectMemory) FindProjectReceipt(_ context.Context, wid, uid, key string) (ProjectReceipt, bool, error) {
	row, ok := m.receipts[wid+":"+uid+":"+key]
	return row, ok, nil
}
func (m *projectMemory) InsertProject(_ context.Context, wid, uid, id, name, key string) error {
	m.projects[wid+":"+id] = ProjectFact{Name: name}
	m.receipts[wid+":"+uid+":"+key] = ProjectReceipt{Name: name, ID: id}
	return nil
}
func (m *projectMemory) AdvanceProject(_ context.Context, wid, id string, revision int64) error {
	row := m.projects[wid+":"+id]
	row.Revision = revision + 1
	m.projects[wid+":"+id] = row
	return nil
}
func (m *projectMemory) ReadStoryboard(_ context.Context, wid, uid, key string, byID, _ bool) (StoredStoryboard, error) {
	for id, row := range m.boards {
		if row.WorkspaceID == wid && ((byID && id == key) || (!byID && row.ProjectRef == key)) {
			return row, nil
		}
	}
	return StoredStoryboard{}, identity.ErrNotFound
}
func (m *projectMemory) InsertStoryboard(_ context.Context, _, _ string, row StoredStoryboard) error {
	m.boards[row.ID] = row
	return nil
}
func (m *projectMemory) UpdateStoryboard(_ context.Context, _, _ string, row StoredStoryboard, _ int64) error {
	m.boards[row.ID] = row
	return nil
}
func (m *projectMemory) ConfirmStoredStoryboard(_ context.Context, _, _, id string) error {
	row := m.boards[id]
	if row.Confirmed {
		return identity.ErrConflict
	}
	row.Confirmed = true
	m.boards[id] = row
	return nil
}
func (m *projectMemory) AppendStoryboardRevision(_ context.Context, row StoredStoryboard, _ bool) error {
	m.history = append(m.history, row)
	return nil
}
func memoryProjectService() (*Service, *projectMemory) {
	m := &projectMemory{projects: map[string]ProjectFact{}, receipts: map[string]ProjectReceipt{}, boards: map[string]StoredStoryboard{}}
	return New(func(_ context.Context, _ identity.Session, _ string, fn func(StoryboardStore) error) error {
		return fn(m)
	}, nil), m
}
func TestProjectDomainReceiptAndAdoptionRevisionWithoutSQL(t *testing.T) {
	s, m := memoryProjectService()
	ctx := context.Background()
	id, created, err := s.CreateProject(ctx, m, "space", "user", " 项目 ", "action")
	if err != nil || !created {
		t.Fatal(id, created, err)
	}
	replay, created, err := s.CreateProject(ctx, m, "space", "user", "项目", "action")
	if err != nil || created || replay != id {
		t.Fatal("receipt not stable", replay, created, err)
	}
	if _, _, err := s.CreateProject(ctx, m, "space", "user", "不同项目", "action"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("reused key changed payload", err)
	}
	if err := s.AdoptProject(ctx, m, "space", id, func(revision int64) (bool, error) {
		if revision != 0 {
			t.Fatal(revision)
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.AdoptProject(ctx, m, "space", id, func(revision int64) (bool, error) {
		if revision != 1 {
			t.Fatal(revision)
		}
		return false, nil
	}); err != nil {
		t.Fatal(err)
	}
	_, revision, err := s.LoadProject(ctx, m, "space", id, false)
	if err != nil || revision != 1 {
		t.Fatal("receipt replay advanced revision", revision, err)
	}
	failure := errors.New("snapshot failure")
	if err := s.AdoptProject(ctx, m, "space", id, func(int64) (bool, error) { return false, failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	_, revision, _ = s.LoadProject(ctx, m, "space", id, false)
	if revision != 1 {
		t.Fatal("failed snapshot advanced revision")
	}
}
func TestStoryboardDomainRejectsStaleAndConfirmedEditsAndPreservesForkHistory(t *testing.T) {
	s, m := memoryProjectService()
	ctx := context.Background()
	session := identity.Session{UserID: "user", IdentityDomain: identity.Merchant}
	project, _, err := s.CreateProject(ctx, m, "space", "user", "项目", "create")
	if err != nil {
		t.Fatal(err)
	}
	row, err := s.SaveStoryboard(ctx, session, "space", project, []byte(`{"shots":["first"]}`), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveStoryboard(ctx, session, "space", project, []byte(`{"shots":[]}`), 0); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale edit", err)
	}
	if err := s.ConfirmStoryboard(ctx, session, "space", row.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveStoryboard(ctx, session, "space", project, []byte(`{"shots":["overwrite"]}`), row.Revision); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("confirmed edit", err)
	}
	fork, err := s.ForkStoryboard(ctx, session, "space", row.ID, []byte(`{"shots":["second"]}`), row.Revision)
	if err != nil || fork.Revision != 2 || fork.Confirmed {
		t.Fatal(fork, err)
	}
	if len(m.history) != 2 || !m.history[0].Confirmed || string(m.history[0].Content) != string(row.Content) || m.history[1].Confirmed {
		t.Fatal("confirmed history changed", m.history)
	}
	if !json.Valid(fork.Content) {
		t.Fatal("fork content")
	}
	if err := s.AdoptProject(ctx, m, "space", project, func(int64) (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmStoryboard(ctx, session, "space", row.ID); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("confirmed stale project", err)
	}
}
