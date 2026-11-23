package creation

import "testing"

func TestStoryboardUsageCountsVerifiedOutputsAndUnicodeCharacters(t *testing.T) {
	c := StoryboardContent{DurationMs: "6000", Shots: []StoryboardShot{{StartMs: "0", EndMs: "2000", Dialogue: "店映🙂"}, {StartMs: "2000", EndMs: "6000", Dialogue: "A"}}}
	got, err := StoryboardUsage(c)
	if err != nil || got.DurationMS != 6000 || got.Shots != 2 || got.Characters != 4 {
		t.Fatal(got, err)
	}
	c.Shots[0].Dialogue = ""
	c.Shots[1].Dialogue = ""
	got, err = StoryboardUsage(c)
	if err != nil || got.Characters != 0 {
		t.Fatal("invented narration", got, err)
	}
	c.DurationMs = "6.0"
	if _, err = StoryboardUsage(c); err == nil {
		t.Fatal("noncanonical duration accepted")
	}
}

func TestStoryboardUsageSeparatesNarrationFromSilentVideo(t *testing.T) {
	c := StoryboardContent{DurationMs: "6000", Shots: []StoryboardShot{{StartMs: "0", EndMs: "2000", Dialogue: "A"}, {StartMs: "2000", EndMs: "6000"}}}
	got, err := StoryboardUsage(c)
	if err != nil || got.NarratedShots != 1 || got.NarrationDurationMS != 2000 || got.Characters != 1 || got.Shots != 2 || got.DurationMS != 6000 {
		t.Fatal(got, err)
	}
	c.Shots[0].Dialogue = ""
	got, err = StoryboardUsage(c)
	if err != nil || got.NarratedShots != 0 || got.NarrationDurationMS != 0 || got.Characters != 0 {
		t.Fatal(got, err)
	}
}
