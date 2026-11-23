package assets

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"dianying.local/backend/internal/assets/facts"
)

type mentionMemory struct {
	fact                         facts.DraftMention
	found                        bool
	err                          error
	workspace, kind, id, version string
}

func (m *mentionMemory) FindDraftMention(_ context.Context, workspace, kind, id, version string) (facts.DraftMention, bool, error) {
	m.workspace, m.kind, m.id, m.version = workspace, kind, id, version
	return m.fact, m.found, m.err
}

func TestDraftMentionResolutionWithoutSQL(t *testing.T) {
	for _, kind := range []string{"product", "store", "brand"} {
		t.Run(kind, func(t *testing.T) {
			store := &mentionMemory{fact: facts.DraftMention{SchemaVersion: 2, Data: json.RawMessage(`{"name":"旧版名称"}`)}, found: true}
			name, available, err := ResolveDraftMention(context.Background(), store, "workspace", kind, "profile", "exact-version")
			if err != nil || !available || name != "旧版名称" || store.workspace != "workspace" || store.kind != kind || store.id != "profile" || store.version != "exact-version" {
				t.Fatalf("exact version resolution: %q %v %v %+v", name, available, err, store)
			}
		})
	}
	store := &mentionMemory{fact: facts.DraftMention{Name: "角色旧版"}, found: true}
	if name, available, err := ResolveDraftMention(context.Background(), store, "workspace", "character", "character", "version"); err != nil || !available || name != "角色旧版" {
		t.Fatalf("character resolution: %q %v %v", name, available, err)
	}
}

func TestDraftMentionRejectsUnavailableFactsAndPropagatesStorageErrors(t *testing.T) {
	storageErr := errors.New("read unavailable")
	for _, test := range []struct {
		name    string
		kind    string
		store   *mentionMemory
		wantErr error
	}{
		{name: "missing exact reference", kind: "product", store: &mentionMemory{}},
		{name: "legacy schema", kind: "product", store: &mentionMemory{found: true, fact: facts.DraftMention{SchemaVersion: 1, Data: json.RawMessage(`{"name":"legacy"}`)}}},
		{name: "corrupt payload", kind: "product", store: &mentionMemory{found: true, fact: facts.DraftMention{SchemaVersion: 2, Data: json.RawMessage(`{"name":`)}}, wantErr: ErrUnavailable},
		{name: "storage failure", kind: "character", store: &mentionMemory{err: storageErr}, wantErr: storageErr},
		{name: "unknown kind", kind: "other", store: &mentionMemory{err: storageErr}},
	} {
		t.Run(test.name, func(t *testing.T) {
			name, available, err := ResolveDraftMention(context.Background(), test.store, "workspace", test.kind, "id", "version")
			if !errors.Is(err, test.wantErr) || available || name != "" {
				t.Fatalf("unavailable reference: %q %v %v", name, available, err)
			}
		})
	}
	if _, _, err := ResolveDraftMention(context.Background(), nil, "workspace", "product", "id", "version"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing port accepted: %v", err)
	}
}
