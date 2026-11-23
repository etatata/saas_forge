package creation

import (
	"encoding/json"
	"strings"
	"testing"
)

// JSON is the public document boundary: old readers must not silently drop
// timing, gain, byte identity or the exact profile when accepting a new schema.
func timelineFixture(t *testing.T) StoryboardContent {
	t.Helper()
	var c StoryboardContent
	raw := `{"licenseRegion":"CN","schemaVersion":2,"script":"商品展示","durationMs":"6000","aspectRatio":"9:16","resolution":"720p","shots":[{"id":"a","title":"开场","startMs":"0","endMs":"3000","dialogue":"新品","characterIds":[],"keyframeVersionId":null,"voiceCharacterId":null},{"id":"b","title":"结尾","startMs":"3000","endMs":"6000","dialogue":"欢迎到店","characterIds":[],"keyframeVersionId":null,"voiceCharacterId":null}],"characters":[],"audioTracks":[{"id":"voice","fileVersionId":"11111111-1111-4111-8111-111111111111","startMs":"0","endMs":"6000","offsetMs":"500","role":"narration","gainMilli":1000,"fileSha256":"` + strings.Repeat("a", 64) + `"}],"captionCues":[{"id":"cue-a","audioTrackId":"voice","startMs":"200","endMs":"2400","text":"新品"},{"id":"cue-b","audioTrackId":"voice","startMs":"3300","endMs":"5500","text":"欢迎到店"}],"productionProfile":{"skillVersionId":"` + profileSkillVersion + `","profileKey":"product-still","digest":"` + compilerProfile(t).Digest + `"}}`
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStoryboardTimelineV2PreservesIndependentCaptionsAndAudioInDigest(t *testing.T) {
	c := timelineFixture(t)
	digest, err := ValidateStoryboardContent(c)
	if err != nil {
		t.Fatal("valid independent sentence windows rejected", err)
	}
	encoded, _ := json.Marshal(c)
	for _, fragment := range []string{`"captionCues"`, `"role":"narration"`, `"gainMilli":1000`, `"fileSha256"`, `"productionProfile"`} {
		if !strings.Contains(string(encoded), fragment) {
			t.Fatal("new source omitted from document", fragment)
		}
	}
	for _, change := range []struct{ from, to string }{
		{`"startMs":"200"`, `"startMs":"201"`},
		{`"text":"新品"`, `"text":"新品上市"`},
		{`"gainMilli":1000`, `"gainMilli":0`},
		{`"role":"narration"`, `"role":"background_music"`},
		{strings.Repeat("a", 64), strings.Repeat("b", 64)},
		{profileSkillVersion, "22222222-2222-4222-8222-222222222222"},
	} {
		var altered StoryboardContent
		_ = json.Unmarshal([]byte(strings.Replace(string(encoded), change.from, change.to, 1)), &altered)
		other, err := ValidateStoryboardContent(altered)
		// Changing a narration to music invalidates its caption references;
		// every other valid edit must have a distinct frozen digest.
		if change.to != `"role":"background_music"` && err != nil {
			t.Fatal("valid source edit rejected", change.from, err)
		}
		if err == nil && other == digest {
			t.Fatal("timeline or source edit did not change the digest", change.from)
		}
	}
}

func TestStoryboardTimelineV2RejectsInvalidWindowsSourcesAndLegacyMixing(t *testing.T) {
	raw, _ := json.Marshal(timelineFixture(t))
	for _, tc := range []struct{ name, from, to string }{
		{"overlapping captions", `"startMs":"3300"`, `"startMs":"2399"`},
		{"unordered captions", `"startMs":"200"`, `"startMs":"3400"`},
		{"out of bounds", `"endMs":"5500"`, `"endMs":"6001"`},
		{"zero caption", `"endMs":"2400"`, `"endMs":"200"`},
		{"empty text", `"text":"新品"`, `"text":" "`},
		{"wrong track", `"audioTrackId":"voice"`, `"audioTrackId":"missing"`},
		{"duplicate caption", `"id":"cue-b"`, `"id":"cue-a"`},
		{"caption before audio", `"startMs":"0","endMs":"6000"`, `"startMs":"500","endMs":"6000"`},
		{"music cannot align speech", `"role":"narration"`, `"role":"background_music"`},
		{"unknown role", `"role":"narration"`, `"role":"filter=exec"`},
		{"missing gain", `,"gainMilli":1000`, ``},
		{"excess gain", `"gainMilli":1000`, `"gainMilli":4001`},
		{"negative gain", `"gainMilli":1000`, `"gainMilli":-1`},
		{"wrong sha", strings.Repeat("a", 64), "bad"},
		{"wrong profile version", profileSkillVersion, "bad"},
		{"missing profile", `"productionProfile":`, `"unusedProfile":`},
		{"legacy mixing", `"schemaVersion":2`, `"schemaVersion":1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c StoryboardContent
			if err := json.Unmarshal([]byte(strings.Replace(string(raw), tc.from, tc.to, 1)), &c); err != nil {
				return // strict decoding is also a valid boundary rejection
			}
			if _, err := ValidateStoryboardContent(c); err == nil {
				t.Fatal("invalid timeline accepted")
			}
		})
	}
}

func TestStoryboardTimelineV2AllowsMixedRolesButNotConcurrentNarration(t *testing.T) {
	c := timelineFixture(t)
	for _, role := range []string{"background_music", "sound_effect"} {
		track := c.AudioTracks[0]
		gain := 0
		track.ID, track.Role, track.GainMilli = role, role, &gain
		c.AudioTracks = append(c.AudioTracks, track)
	}
	if _, err := ValidateStoryboardContent(c); err != nil {
		t.Fatal("explicit overlapping music/effects or zero gain rejected", err)
	}
	c.AudioTracks[1].Role = "narration"
	if _, err := ValidateStoryboardContent(c); err == nil {
		t.Fatal("overlapping narration accepted")
	}
	// A silent timeline still explicitly records an empty caption collection.
	c.AudioTracks = []StoryboardAudio{}
	empty := []StoryboardCaptionCue{}
	c.CaptionCues = &empty
	if _, err := ValidateStoryboardContent(c); err != nil {
		t.Fatal("silent timeline rejected", err)
	}
	raw, _ := json.Marshal(c)
	if !strings.Contains(string(raw), `"captionCues":[]`) {
		t.Fatal("empty cues lost their schema-2 presence")
	}
}

func TestLegacyStoryboardCompilerDoesNotDropV2Timeline(t *testing.T) {
	in := shotCompilerFixture()
	in.Content = timelineFixture(t)
	in.Limits.MaxShots, in.Limits.MaxKeyframes = 2, 2
	if _, err := CompileShots(in); err == nil {
		t.Fatal("legacy compiler accepted a timeline it cannot render")
	}
}

func TestStoryboardTimelineKeepsLegacySerializationAndDigest(t *testing.T) {
	c := documentFixture()
	digest, err := ValidateStoryboardContent(c)
	if err != nil || digest != "733f348aa2e20e00d308616cebf7581acf0d47998dfd405a11fd1c75ef483ae2" {
		t.Fatal("legacy bytes or digest changed", digest, err)
	}
	raw, _ := json.Marshal(c)
	for _, fragment := range []string{`"captionCues":null,`, `"productionProfile":null,`} {
		var legacy StoryboardContent
		if err := json.Unmarshal([]byte(strings.Replace(string(raw), `{`, `{`+fragment, 1)), &legacy); err == nil {
			t.Fatal("legacy decoder silently discarded schema-2 field", fragment)
		}
	}
	var unknown StoryboardContent
	if err := json.Unmarshal([]byte(strings.Replace(string(raw), `{`, `{"unknown":true,`, 1)), &unknown); err == nil {
		t.Fatal("decoder accepted an unknown field")
	}
}
