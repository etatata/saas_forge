package media

import (
	"context"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

type workMemory struct {
	works    []Work
	versions []WorkVersion
}

func (m *workMemory) DBNow(context.Context) (time.Time, error) {
	return time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC), nil
}
func (m *workMemory) FindVersionByOrigin(_ context.Context, wid, graph, node string) (WorkVersion, bool, error) {
	for _, v := range m.versions {
		if v.WorkspaceID == wid && v.GraphID == graph && v.NodeKey == node {
			return v, true, nil
		}
	}
	return WorkVersion{}, false, nil
}
func (m *workMemory) LockOrCreateWork(_ context.Context, w Work) (Work, error) {
	for _, old := range m.works {
		if old.WorkspaceID == w.WorkspaceID && old.TaskID == w.TaskID {
			return old, nil
		}
	}
	m.works = append(m.works, w)
	return w, nil
}
func (m *workMemory) NextWorkOrdinal(_ context.Context, wid, id string) (int64, error) {
	var max int64
	for _, v := range m.versions {
		if v.WorkspaceID == wid && v.WorkID == id && v.Ordinal > max {
			max = v.Ordinal
		}
	}
	return max + 1, nil
}
func (m *workMemory) InsertWorkVersion(_ context.Context, v WorkVersion) error {
	m.versions = append(m.versions, v)
	return nil
}
func workSourceFixture() VersionSource {
	return VersionSource{WorkScope: WorkScope{WorkspaceID: kernel.NewID(), ProjectID: kernel.NewID(), RequestID: kernel.NewID(), TaskID: kernel.NewID(), TaskKind: "single", VariantKey: "single"}, CompositionOrigin: CompositionOrigin{RunID: kernel.NewID(), GraphID: kernel.NewID(), NodeKey: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}
}

func TestWorkVersionKeepsLogicalComposeIdentityAcrossRecoveryAndNewIntent(t *testing.T) {
	s := &workMemory{}
	source := workSourceFixture()
	ctx := context.Background()
	first, err := PrepareWorkVersionTx(ctx, s, source)
	if err != nil || first.ID == "" || first.ComposeJobID == "" || first.Ordinal != 1 {
		t.Fatal("composition identity was not established", err)
	}
	again, err := PrepareWorkVersionTx(ctx, s, source)
	if err != nil || again != first || len(s.versions) != 1 {
		t.Fatal("original composition created another version", err)
	}
	// The physical job and recovery cycle are intentionally absent from the
	// source identity. A new confirmed graph is a distinct explicit intent.
	source.GraphID = kernel.NewID()
	next, err := PrepareWorkVersionTx(ctx, s, source)
	if err != nil || next.ID == first.ID || next.WorkID != first.WorkID || next.ComposeJobID == first.ComposeJobID || next.Ordinal != 2 {
		t.Fatal("new intent lost the original work or merged identical content", err)
	}
}
