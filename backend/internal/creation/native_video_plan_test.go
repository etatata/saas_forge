package creation

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func nativePlanContent(t *testing.T) StoryboardContent {
	c := timelineFixture(t)
	c.AudioTracks = []StoryboardAudio{}
	empty := []StoryboardCaptionCue{}
	c.CaptionCues = &empty
	c.Shots[0].EndMs = "2400"
	c.Shots[1].StartMs = "2400"
	return c
}
func TestNativeVideoPlanKeepsEditWindowsAndDeclaresActualRequests(t *testing.T) {
	c := nativePlanContent(t)
	before, _ := json.Marshal(c)
	p, err := PlanNativeVideo(c, []int{2, 3, 4, 5, 6}, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	if p.TotalNativeSeconds != "7" || len(p.Shots) != 2 || p.Shots[0].NativeSeconds != 3 || p.Shots[0].SourceEndMs != "2400" || p.Shots[1].NativeSeconds != 4 || p.Shots[1].SourceEndMs != "3600" {
		t.Fatal("native request plan concealed padding or changed editing", p)
	}
	after, _ := json.Marshal(c)
	if string(before) != string(after) {
		t.Fatal("planning changed confirmed edit data")
	}
	more, err := PlanNativeVideo(c, []int{5, 10}, strings.Repeat("a", 64))
	if err != nil || more.TotalNativeSeconds != "10" || more.Shots[0].NativeSeconds != 5 {
		t.Fatal("planner used a duration not in the declared native set", more, err)
	}
	again, err := PlanNativeVideo(c, []int{2, 3, 4, 5, 6}, strings.Repeat("a", 64))
	if err != nil || !reflect.DeepEqual(again, p) {
		t.Fatal("plan not deterministic", err)
	}
}
func TestNativeVideoPlanRejectsUnavailableSetsAndMismatchedSource(t *testing.T) {
	c := nativePlanContent(t)
	for _, values := range [][]int{nil, {}, {2}, {0, 3}, {4, 3}, {3, 3}} {
		if _, err := PlanNativeVideo(c, values, strings.Repeat("a", 64)); err == nil {
			t.Fatal("unknown/invalid/inadequate set accepted", values)
		}
	}
	if _, err := PlanNativeVideo(c, []int{3, 4}, "missing"); err == nil {
		t.Fatal("missing frozen constraint source accepted")
	}
}

func TestNarrationCorrectionInvalidatesDerivedNativePlanOnly(t *testing.T) {
	doc := narrationDocument(t)
	candidate, err := BuildNarrationAlignment(doc, narrationInput())
	if err != nil {
		t.Fatal(err)
	}
	doc.Content, err = ApplyNarrationAlignment(doc, candidate)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PlanNativeVideo(doc.Content, []int{3, 4, 5, 6}, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	doc.Content.NativeVideoPlan = &p
	doc.Digest, err = ValidateStoryboardContent(doc.Content)
	if err != nil {
		t.Fatal(err)
	}
	in := narrationInput()
	in.Method = "manual_correction"
	in.Sentences[0].EndMs = "1950"
	candidate, err = BuildNarrationAlignment(doc, in)
	if err != nil {
		t.Fatal(err)
	}
	next, err := ApplyNarrationAlignment(doc, candidate)
	if err != nil || next.NativeVideoPlan != nil || doc.Content.NativeVideoPlan == nil || next.Shots[0].EndMs != doc.Content.Shots[0].EndMs {
		t.Fatal("correction reused stale native plan or rewrote original edit", err)
	}
}

func TestNativeTimelineRepairDerivesSameTimesFromExactReplacementFrame(t *testing.T) {
	id, doc, frame := repairMaterializationFixture(t)
	c := nativePlanContent(t)
	c.Shots = c.Shots[:1]
	c.Shots[0].ID = frame.ItemKey
	c.Shots[0].EndMs = "6000"
	c.Shots[0].KeyframeVersionID = doc.Content.Shots[0].KeyframeVersionID
	p, err := PlanNativeVideo(c, []int{6, 10}, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	c.NativeVideoPlan = &p
	doc.Content = c
	doc.Digest, err = ValidateStoryboardContent(c)
	if err != nil {
		t.Fatal(err)
	}
	out, err := BuildRepairFrameMaterialization(id, doc, frame)
	if err != nil || out.Content.NativeVideoPlan == nil || out.Content.NativeVideoPlan.SourceDigest == p.SourceDigest || !reflect.DeepEqual(out.Content.NativeVideoPlan.Shots, p.Shots) || out.Content.NativeVideoPlan.TotalNativeSeconds != p.TotalNativeSeconds {
		t.Fatal("repair lost original native mapping", err)
	}
	if doc.Content.NativeVideoPlan.SourceDigest != p.SourceDigest || *doc.Content.Shots[0].KeyframeVersionID == frame.FileVersionID {
		t.Fatal("repair mutated original snapshot")
	}
}
