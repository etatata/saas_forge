package media

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"errors"
	"strings"
	"testing"
)

type bindingMemory struct {
	*workMemory
	bindings map[string]CompositionBinding
}

func (m *bindingMemory) FindWorkVersion(_ context.Context, wid, id string) (WorkVersion, bool, error) {
	for _, v := range m.versions {
		if v.WorkspaceID == wid && v.ID == id {
			return v, true, nil
		}
	}
	return WorkVersion{}, false, nil
}
func (m *bindingMemory) FindCompositionBinding(_ context.Context, wid, id string) (CompositionBinding, bool, error) {
	b, ok := m.bindings[id]
	return b, ok && b.WorkspaceID == wid, nil
}
func (m *bindingMemory) InsertCompositionBinding(_ context.Context, b CompositionBinding) error {
	m.bindings[b.WorkVersionID] = b
	return nil
}
func TestCompositionBindingKeepsLogicalOriginAndExactMaterializedBytes(t *testing.T) {
	manifest, limits := compositionFixture()
	plan, e := CompileComposition(manifest, limits)
	if e != nil {
		t.Fatal(e)
	}
	m := &bindingMemory{workMemory: &workMemory{}, bindings: map[string]CompositionBinding{}}
	source := workSourceFixture()
	source.WorkspaceID = manifest.WorkspaceID
	source.SpecDigest = plan.SpecDigest()
	source.InputDigest = strings.Repeat("c", 64)
	version, e := PrepareWorkVersionTx(context.Background(), m, source)
	if e != nil {
		t.Fatal(e)
	}
	first, e := BindCompositionPlanTx(context.Background(), m, version.WorkspaceID, version.ID, plan)
	if e != nil || first.LogicalInputDigest != source.InputDigest || first.MaterializedInputDigest != plan.InputDigest() || !CompositionBindingMatches(first, version, plan) {
		t.Fatal("exact materialization not bound", first, e)
	}
	again, e := BindCompositionPlanTx(context.Background(), m, version.WorkspaceID, version.ID, plan)
	if e != nil || again.MaterializedInputDigest != first.MaterializedInputDigest || len(m.bindings) != 1 {
		t.Fatal("binding replay changed source", e)
	}
	manifest.Shots[0].File.SHA256 = strings.Repeat("d", 64)
	changed, e := CompileComposition(manifest, limits)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = BindCompositionPlanTx(context.Background(), m, version.WorkspaceID, version.ID, changed); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("actual source rewritten under old logical digest", e)
	}
	manifest.Output.Width = 256
	wrongSpec, e := CompileComposition(manifest, limits)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = BindCompositionPlanTx(context.Background(), m, version.WorkspaceID, version.ID, wrongSpec); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("output specification rewritten", e)
	}
}
