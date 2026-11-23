package creation

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
	"time"
)

type outputMemory struct {
	rows      map[string]StageOutput
	published map[string]string
}

func (m *outputMemory) FindStageOutput(_ context.Context, wid, job string) (StageOutput, bool, error) {
	r, ok := m.rows[job]
	return r, ok && r.WorkspaceID == wid, nil
}
func (m *outputMemory) InsertStageOutput(_ context.Context, r StageOutput) error {
	m.rows[r.JobID] = r
	return nil
}
func (m *outputMemory) FindStagePublication(_ context.Context, wid, job string) (string, bool, error) {
	id, ok := m.published[job]
	return id, ok, nil
}
func (m *outputMemory) InsertStagePublication(_ context.Context, r StageOutput, result string) error {
	m.published[r.JobID] = result
	return nil
}
func testStageOutput() StageOutput {
	return StageOutput{ID: kernel.NewID(), WorkspaceID: kernel.NewID(), ProjectID: kernel.NewID(), TaskID: kernel.NewID(), RequestID: kernel.NewID(), RunID: kernel.NewID(), JobID: kernel.NewID(), AttemptID: kernel.NewID(), CreatorID: kernel.NewID(), Kind: "keyframe", ItemKey: "shot-1", InputDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Digest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", FileID: kernel.NewID(), FileVersionID: kernel.NewID(), ByteSize: 123, Width: 928, Height: 1664, ContentType: "image/png", CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
}
func TestStageOutputReplayKeepsExactArtifactAndPublication(t *testing.T) {
	m := &outputMemory{rows: map[string]StageOutput{}, published: map[string]string{}}
	ctx := context.Background()
	r := testStageOutput()
	first, e := StageOutputTx(ctx, m, r)
	if e != nil {
		t.Fatal(e)
	}
	again, e := StageOutputTx(ctx, m, r)
	if e != nil || first.ID != again.ID {
		t.Fatal(e)
	}
	changed := r
	changed.Digest = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if _, e := StageOutputTx(ctx, m, changed); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("existing artifact changed", e)
	}
	result := kernel.NewID()
	if e := PublishStageOutputTx(ctx, m, r, result); e != nil {
		t.Fatal(e)
	}
	if e := PublishStageOutputTx(ctx, m, r, result); e != nil {
		t.Fatal(e)
	}
	if e := PublishStageOutputTx(ctx, m, r, kernel.NewID()); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("published output changed result identity", e)
	}
}
func TestStageOutputRejectsUndecodedAndCrossKindFiles(t *testing.T) {
	for _, change := range []func(*StageOutput){func(r *StageOutput) { r.Width = 0 }, func(r *StageOutput) { r.ContentType = "video/mp4" }, func(r *StageOutput) { r.FileVersionID = "" }, func(r *StageOutput) { r.Kind = "voice" }} {
		m := &outputMemory{rows: map[string]StageOutput{}}
		r := testStageOutput()
		change(&r)
		if _, e := StageOutputTx(context.Background(), m, r); !errors.Is(e, kernel.ErrInvalid) || len(m.rows) != 0 {
			t.Fatal("unsafe stage output stored", e)
		}
	}
}
