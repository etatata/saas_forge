package media

import (
	"strings"
	"testing"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

func compositionFixture() (CompositionManifest, CompositionLimits) {
	wid := kernel.NewID()
	file := func(kind string) filevault.ReadyFileVersion {
		return filevault.ReadyFileVersion{WorkspaceID: wid, FileID: kernel.NewID(), VersionID: kernel.NewID(), SHA256: strings.Repeat("a", 64), Kind: kind, ByteSize: 100}
	}
	m := CompositionManifest{Schema: 1, WorkspaceID: wid, Output: CompositionSpec{Width: 128, Height: 72, FPS: 10, DurationMS: 2000, Audio: true},
		Shots:    []CompositionShot{{File: file("video"), DurationMS: 1000, Fit: "contain"}, {File: file("video"), StartMS: 250, DurationMS: 1000, Fit: "cover"}},
		Tracks:   []CompositionTrack{{File: file("audio"), StartMS: 100, AtMS: 500, DurationMS: 1000, GainMilli: 1000}},
		Captions: []CompositionCaption{{StartMS: 250, EndMS: 1500, Text: "合成验收：商品与活动"}}}
	return m, CompositionLimits{MaxDurationMS: 600000, MaxWidth: 4096, MaxHeight: 4096, MaxInputs: 400, MaxCaptionBytes: 3000000}
}

// A manifest must freeze exact references, ordering, timing and output together.
func TestCompositionManifestFreezesInputAndSpecAndNeverAliasesCaller(t *testing.T) {
	m, limits := compositionFixture()
	plan, err := CompileComposition(m, limits)
	if err != nil || len(plan.InputDigest()) != 64 || len(plan.SpecDigest()) != 64 {
		t.Fatal("valid frozen composition rejected", err)
	}
	oldInput, oldSpec := plan.InputDigest(), plan.SpecDigest()
	m.Shots[0].DurationMS = 500
	m.Captions[0].Text = "other"
	frozen := plan.Manifest()
	if frozen.Shots[0].DurationMS != 1000 || frozen.Captions[0].Text != "合成验收：商品与活动" {
		t.Fatal("caller mutated frozen plan")
	}
	frozen.Shots[0].File.SHA256 = strings.Repeat("b", 64)
	if plan.Manifest().Shots[0].File.SHA256 != strings.Repeat("a", 64) {
		t.Fatal("read projection mutated frozen plan")
	}
	frozen = plan.Manifest()
	frozen.Tracks[0].AtMS = 0
	next, err := CompileComposition(frozen, limits)
	if err != nil || next.InputDigest() == oldInput || next.SpecDigest() != oldSpec {
		t.Fatal("audio timing did not change input independently", err)
	}
	frozen.Output.FPS = 20
	next, err = CompileComposition(frozen, limits)
	if err != nil || next.SpecDigest() == oldSpec {
		t.Fatal("output change retained old specification", err)
	}
}

// Invalid timing, unsupported interpolation, foreign bytes and unbounded work fail
// before any filesystem, decoder or process operation can run.
func TestCompositionManifestRejectsUnsafeOrInconsistentInputs(t *testing.T) {
	for _, change := range []func(*CompositionManifest){
		func(x *CompositionManifest) { x.Schema = 0 }, func(x *CompositionManifest) { x.WorkspaceID = "../../etc/passwd" },
		func(x *CompositionManifest) { x.Shots[0].File.WorkspaceID = kernel.NewID() }, func(x *CompositionManifest) { x.Shots[0].File.SHA256 = "https://example.test" },
		func(x *CompositionManifest) { x.Shots[0].File.ByteSize = 0 }, func(x *CompositionManifest) { x.Shots[0].File.Kind = "image" },
		func(x *CompositionManifest) { x.Shots[0].DurationMS++ }, func(x *CompositionManifest) { x.Shots[0].StartMS = -1 },
		func(x *CompositionManifest) { x.Shots[0].Fit = "scale=1:1;movie=https://example.test" },
		func(x *CompositionManifest) { x.Output.Width = 127 }, func(x *CompositionManifest) { x.Output.FPS = 0 },
		func(x *CompositionManifest) { x.Output.Audio = false }, func(x *CompositionManifest) { x.Tracks[0].AtMS = 1500 },
		func(x *CompositionManifest) { x.Tracks[0].GainMilli = -1 }, func(x *CompositionManifest) { x.Captions[0].EndMS = 2001 },
		func(x *CompositionManifest) { x.Captions[0].Text = "private\x00control" },
	} {
		m, limits := compositionFixture()
		change(&m)
		if _, err := CompileComposition(m, limits); err == nil {
			t.Fatal("unsafe composition accepted")
		}
	}
	m, limits := compositionFixture()
	limits.MaxInputs = 1
	if _, err := CompileComposition(m, limits); err == nil {
		t.Fatal("input budget bypassed")
	}
	_, limits = compositionFixture()
	limits.MaxDurationMS = 1999
	if _, err := CompileComposition(m, limits); err == nil {
		t.Fatal("duration budget bypassed")
	}
	_, limits = compositionFixture()
	limits.MaxCaptionBytes = 1
	if _, err := CompileComposition(m, limits); err == nil {
		t.Fatal("caption budget bypassed")
	}
}

func TestCompositionManifestAllocatesFramesOnCumulativeTimeline(t *testing.T) {
	m, limits := compositionFixture()
	m.Output.DurationMS = 600
	m.Output.Audio = false
	m.Tracks = nil
	m.Captions = nil
	red, blue := m.Shots[0], m.Shots[1]
	red.StartMS, blue.StartMS = 0, 0
	red.DurationMS, blue.DurationMS = 150, 150
	m.Shots = []CompositionShot{red, red, red, blue}
	p, err := CompileComposition(m, limits)
	if err != nil {
		t.Fatal(err)
	}
	counts := p.ShotFrames()
	want := []int64{2, 1, 2, 1}
	if len(counts) != 4 {
		t.Fatal("frame allocation missing")
	}
	for n := range counts {
		if counts[n] != want[n] {
			t.Fatal("per-shot rounding changed cumulative boundaries", counts)
		}
	}
	// A shot that cannot own even one frame must be reported, never silently lost.
	m.Shots[0].DurationMS = 1
	m.Shots[1].DurationMS = 299
	if _, err := CompileComposition(m, limits); err == nil {
		t.Fatal("invisible shot silently accepted")
	}
}
