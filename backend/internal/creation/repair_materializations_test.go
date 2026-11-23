package creation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

func repairMaterializationFixture(t *testing.T) (string, StoryboardDocument, StageOutput) {
	t.Helper()
	old := "33333333-3333-4333-8333-333333333333"
	c := StoryboardContent{LicenseRegion: "CN", SchemaVersion: 1, Script: "白色陶瓷杯", DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", Characters: []StoryboardCharacter{}, AudioTracks: []StoryboardAudio{{ID: "audio1", FileVersionID: "ffffffff-ffff-4fff-8fff-ffffffffffff", StartMs: "0", EndMs: "6000", OffsetMs: "0"}}, Shots: []StoryboardShot{{ID: "shot1", Title: "杯子特写", StartMs: "0", EndMs: "6000", Dialogue: "原确认台词", CharacterIDs: []string{}, KeyframeVersionID: &old}}}
	digest, e := ValidateStoryboardContent(c)
	if e != nil {
		t.Fatal(e)
	}
	doc := StoryboardDocument{ID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", WorkspaceID: "11111111-1111-4111-8111-111111111111", ProjectID: "22222222-2222-4222-8222-222222222222", Revision: "1", ProjectRevision: "4", Confirmed: true, Digest: digest, Content: c}
	frame := StageOutput{ID: "55555555-5555-4555-8555-555555555555", WorkspaceID: doc.WorkspaceID, ProjectID: doc.ProjectID, TaskID: "66666666-6666-4666-8666-666666666666", RequestID: "77777777-7777-4777-8777-777777777777", RunID: "88888888-8888-4888-8888-888888888888", JobID: "99999999-9999-4999-8999-999999999999", AttemptID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", CreatorID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", Kind: "keyframe", ItemKey: "shot1", InputDigest: strings.Repeat("b", 64), Digest: strings.Repeat("a", 64), FileID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", FileVersionID: "44444444-4444-4444-8444-444444444444", ContentType: "image/png", ByteSize: 100, Width: 928, Height: 1664, CreatedAt: time.Unix(100, 0)}
	return "dddddddd-dddd-4ddd-8ddd-dddddddddddd", doc, frame
}

type repairMaterializationMemory struct{ saved *RepairFrameMaterialization }

func (m *repairMaterializationMemory) LockRepairMaterialization(context.Context, string, string) error {
	return nil
}
func (m *repairMaterializationMemory) FindRepairMaterialization(context.Context, string, string) (RepairFrameMaterialization, bool, error) {
	if m.saved == nil {
		return RepairFrameMaterialization{}, false, nil
	}
	var out RepairFrameMaterialization
	raw, _ := json.Marshal(m.saved)
	e := json.Unmarshal(raw, &out)
	return out, e == nil, e
}
func (m *repairMaterializationMemory) InsertRepairMaterialization(_ context.Context, in RepairFrameMaterialization) error {
	if m.saved != nil {
		return errors.New("duplicate materialization insert")
	}
	raw, _ := json.Marshal(in)
	return json.Unmarshal(raw, &m.saved)
}

func TestRepairFrameMaterializationTransactionRevalidatesEveryReplay(t *testing.T) {
	id, doc, frame := repairMaterializationFixture(t)
	ctx := context.Background()
	store := &repairMaterializationMemory{}
	verify := func(context.Context) (StoryboardDocument, StageOutput, error) { return doc, frame, nil }
	first, e := MaterializeRepairFrameTx(ctx, store, doc.WorkspaceID, id, verify)
	if e != nil {
		t.Fatal(e)
	}
	again, e := MaterializeRepairFrameTx(ctx, store, doc.WorkspaceID, id, verify)
	if e != nil || !reflect.DeepEqual(first, again) {
		t.Fatal("materialization replay changed immutable content", e)
	}
	if _, e = MaterializeRepairFrameTx(ctx, store, doc.WorkspaceID, id, nil); !errors.Is(e, ErrUnavailable) {
		t.Fatal("replay bypassed registered source verifier", e)
	}
	if _, e = MaterializeRepairFrameTx(ctx, store, doc.WorkspaceID, id, func(context.Context) (StoryboardDocument, StageOutput, error) { return doc, frame, kernel.ErrForbidden }); !errors.Is(e, kernel.ErrForbidden) {
		t.Fatal("revoked replay bypassed current source gates", e)
	}
	frame.FileVersionID = "99999999-9999-4999-8999-999999999999"
	if _, e = MaterializeRepairFrameTx(ctx, store, doc.WorkspaceID, id, verify); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("repair materialization replaced its exact frame", e)
	}
	if !reflect.DeepEqual(*store.saved, first) {
		t.Fatal("rejected replay changed stored materialization")
	}
}

// Wrong-frame substitution or an in-place editor rewrite must fail this test.
func TestRepairFrameMaterializationPreservesConfirmedFactsAndSourceIdentity(t *testing.T) {
	id, doc, frame := repairMaterializationFixture(t)
	before, e := json.Marshal(doc)
	if e != nil {
		t.Fatal(e)
	}
	out, e := BuildRepairFrameMaterialization(id, doc, frame)
	if e != nil {
		t.Fatal(e)
	}
	if out.RepairID != id || out.WorkspaceID != doc.WorkspaceID || out.ProjectID != doc.ProjectID || out.TaskID != frame.TaskID || out.RequestID != frame.RequestID || out.RunID != frame.RunID || out.SourceDocumentID != doc.ID || out.SourceRevision != "1" || out.SourceDigest != doc.Digest || out.FrameOutputID != frame.ID || out.FrameVersionID != frame.FileVersionID || out.FrameSHA256 != frame.Digest {
		t.Fatal("derived repair snapshot lost its source or new frame")
	}
	newFrame := "44444444-4444-4444-8444-444444444444"
	want := StoryboardContent{LicenseRegion: "CN", SchemaVersion: 1, Script: "白色陶瓷杯", DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", Characters: []StoryboardCharacter{}, AudioTracks: []StoryboardAudio{{ID: "audio1", FileVersionID: "ffffffff-ffff-4fff-8fff-ffffffffffff", StartMs: "0", EndMs: "6000", OffsetMs: "0"}}, Shots: []StoryboardShot{{ID: "shot1", Title: "杯子特写", StartMs: "0", EndMs: "6000", Dialogue: "原确认台词", CharacterIDs: []string{}, KeyframeVersionID: &newFrame}}}
	if !reflect.DeepEqual(out.Content, want) {
		t.Fatal("repair changed confirmed content outside its new frame")
	}
	raw, e := json.Marshal(want)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(raw)
	if out.Digest != hex.EncodeToString(h[:]) || out.Digest == out.SourceDigest {
		t.Fatal("derived digest did not bind the exact new frame")
	}
	after, _ := json.Marshal(doc)
	if string(before) != string(after) {
		t.Fatal("materialization overwrote original confirmed source")
	}
	// A caller changing its derived view cannot mutate the frozen source slices.
	out.Content.Shots[0].Dialogue = "changed"
	out.Content.AudioTracks[0].EndMs = "1"
	if doc.Content.Shots[0].Dialogue != "原确认台词" || doc.Content.AudioTracks[0].EndMs != "6000" {
		t.Fatal("derived content shares mutable source storage")
	}
}

func TestRepairFrameMaterializationRejectsUnverifiedOrUnrelatedSource(t *testing.T) {
	for _, name := range []string{"unconfirmed", "source digest", "source revision", "workspace", "project", "shot", "old frame", "missing source frame", "video", "multiple shots", "missing origin"} {
		t.Run(name, func(t *testing.T) {
			id, doc, frame := repairMaterializationFixture(t)
			switch name {
			case "unconfirmed":
				doc.Confirmed = false
			case "source digest":
				doc.Digest = strings.Repeat("a", 64)
			case "source revision":
				doc.Revision = "01"
			case "workspace":
				frame.WorkspaceID = "99999999-9999-4999-8999-999999999999"
			case "project":
				frame.ProjectID = "99999999-9999-4999-8999-999999999999"
			case "shot":
				frame.ItemKey = "another-shot"
			case "old frame":
				frame.FileVersionID = *doc.Content.Shots[0].KeyframeVersionID
			case "missing source frame":
				doc.Content.Shots[0].KeyframeVersionID = nil
				doc.Digest, _ = ValidateStoryboardContent(doc.Content)
			case "video":
				frame.Kind = "video"
				frame.ContentType = "video/mp4"
				frame.DurationMS = 6000
			case "multiple shots":
				doc.Content.Shots[0].EndMs = "3000"
				second := doc.Content.Shots[0]
				second.ID, second.StartMs, second.EndMs = "shot2", "3000", "6000"
				doc.Content.Shots = append(doc.Content.Shots, second)
				var e error
				doc.Digest, e = ValidateStoryboardContent(doc.Content)
				if e != nil {
					t.Fatal("valid multi-shot precondition", e)
				}
			case "missing origin":
				id = ""
			}
			if _, e := BuildRepairFrameMaterialization(id, doc, frame); e == nil {
				t.Fatal("unrelated repair frame accepted")
			}
		})
	}
}
