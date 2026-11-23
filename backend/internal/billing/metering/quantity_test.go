package metering

import "testing"

func TestQuantityUsesCapabilityAndFrozenUnit(t *testing.T) {
	for _, tc := range []struct {
		capability, unit string
		facts            Facts
		want             string
	}{
		{"script.generate", "request", Facts{Outputs: 1}, "1"},
		{"script.generate", "call", Facts{Outputs: 1}, "1"},
		{"script.generate", "unit", Facts{Outputs: 1}, "1"},
		{"image.generate", "image", Facts{Outputs: 4}, "4"},
		{"image.generate", "request", Facts{Outputs: 4}, "4"},
		{"image.generate", "call", Facts{Outputs: 4}, "4"},
		{"image.generate", "unit", Facts{Outputs: 4}, "4"},
		{"video.image_to_video", "second", Facts{Outputs: 2, DurationMS: 6500}, "6.5"},
		{"video.image_to_video", "shot", Facts{Outputs: 2, DurationMS: 6500}, "2"},
		{"video.image_to_video", "request", Facts{Outputs: 2, DurationMS: 6500}, "2"},
		{"video.image_to_video", "call", Facts{Outputs: 2, DurationMS: 6500}, "2"},
		{"video.image_to_video", "unit", Facts{Outputs: 2, DurationMS: 6500}, "2"},
		{"speech.synthesize", "character", Facts{Outputs: 2, Characters: 123}, "123"},
		{"speech.synthesize", "character", Facts{Outputs: 2, Characters: 0}, "0"},
		{"speech.synthesize", "second", Facts{Outputs: 2, DurationMS: 1501}, "1.501"},
		{"speech.synthesize", "request", Facts{Outputs: 2}, "2"},
		{"speech.synthesize", "call", Facts{Outputs: 2}, "2"},
		{"speech.synthesize", "unit", Facts{Outputs: 2}, "2"},
	} {
		t.Run(tc.capability+"/"+tc.unit+"/"+tc.want, func(t *testing.T) {
			got, err := Quantity(tc.capability, tc.unit, tc.facts)
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %s", got, err, tc.want)
			}
		})
	}
}

func TestQuantityRejectsUnknownCombinationAndMissingFacts(t *testing.T) {
	for _, tc := range []struct {
		capability, unit string
		facts            Facts
	}{
		{"script.generate", "second", Facts{Outputs: 1, DurationMS: 1000}},
		{"image.generate", "shot", Facts{Outputs: 1}},
		{"video.image_to_video", "image", Facts{Outputs: 1}},
		{"speech.synthesize", "image", Facts{Outputs: 1}},
		{"other", "request", Facts{Outputs: 1}}, {"script.generate", "", Facts{Outputs: 1}},
		{"video.image_to_video", "second", Facts{Outputs: 1}},
		{"image.generate", "image", Facts{}},
		{"script.generate", "request", Facts{Outputs: -1}},
		{"speech.synthesize", "character", Facts{Characters: -1}},
	} {
		if _, err := Quantity(tc.capability, tc.unit, tc.facts); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
}

func TestRequireWithinUsesExactDecimals(t *testing.T) {
	facts := Facts{Outputs: 2, DurationMS: 1501}
	for _, tc := range []struct {
		maximum string
		allowed bool
	}{{"1.501", true}, {"1.5010", true}, {"1.500999999999999999", false}, {"0", false}, {"1e3", false}, {"-1", false}, {"", false}} {
		if err := RequireWithin("video.image_to_video", "second", tc.maximum, facts); (err == nil) != tc.allowed {
			t.Fatalf("maximum=%s error=%v", tc.maximum, err)
		}
	}
	if err := RequireWithin("video.image_to_video", "shot", "2", facts); err != nil {
		t.Fatal(err)
	}
	if err := RequireWithin("video.image_to_video", "shot", "1", facts); err == nil {
		t.Fatal("count exceeded frozen maximum")
	}
}
