package media

import (
	"context"
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

type outputMemory struct {
	workMemory
	outputs []WorkOutput
}

func (m *outputMemory) LockWorkVersion(_ context.Context, wid, id string) (WorkVersion, error) {
	for _, v := range m.versions {
		if v.WorkspaceID == wid && v.ID == id {
			return v, nil
		}
	}
	return WorkVersion{}, kernel.ErrNotFound
}
func (m *outputMemory) FindWorkOutput(_ context.Context, wid, id string) (WorkOutput, bool, error) {
	for _, o := range m.outputs {
		if o.WorkspaceID == wid && o.WorkVersionID == id {
			return o, true, nil
		}
	}
	return WorkOutput{}, false, nil
}
func (m *outputMemory) InsertWorkOutput(_ context.Context, o WorkOutput) error {
	m.outputs = append(m.outputs, o)
	return nil
}

type fileIdentityMemory struct{ fact filevault.ReadyFileVersion }

func (m *fileIdentityMemory) ReadyFileVersion(context.Context, string, string, string) (filevault.ReadyFileVersion, error) {
	return m.fact, nil
}

func TestWorkOutputKeepsExactFileAndOriginalPublication(t *testing.T) {
	ctx := context.Background()
	store := &outputMemory{}
	v, err := PrepareWorkVersionTx(ctx, store, workSourceFixture())
	if err != nil {
		t.Fatal(err)
	}
	files := &fileIdentityMemory{fact: filevault.ReadyFileVersion{WorkspaceID: v.WorkspaceID, FileID: kernel.NewID(), VersionID: kernel.NewID(), SHA256: strings.Repeat("c", 64), Kind: "video", ByteSize: 64}}
	ref := FileReference{FileID: files.fact.FileID, VersionID: files.fact.VersionID}
	pub := OutputPublication{RunID: v.RunID, GraphID: v.GraphID, NodeKey: v.NodeKey, JobID: kernel.NewID(), ResultID: kernel.NewID(), Cycle: 1, Fence: 1}
	first, err := BindWorkOutputTx(ctx, store, files, v.WorkspaceID, v.ID, pub, ref)
	if err != nil || first.File != files.fact {
		t.Fatal("exact output identity was not bound", err)
	}
	pub.Cycle++
	pub.JobID = kernel.NewID()
	pub.ResultID = kernel.NewID()
	again, err := BindWorkOutputTx(ctx, store, files, v.WorkspaceID, v.ID, pub, ref)
	if err != nil || again != first || len(store.outputs) != 1 {
		t.Fatal("same logical composition rewrote original provenance", err)
	}
	files.fact.VersionID = kernel.NewID()
	ref.VersionID = files.fact.VersionID
	if _, err := BindWorkOutputTx(ctx, store, files, v.WorkspaceID, v.ID, pub, ref); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("same hash replaced an exact published file", err)
	}
}
