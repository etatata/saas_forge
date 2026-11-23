package ai

import (
	"testing"
)

func TestNativeUsageKeepsOnlyTypedObservedQuantities(t *testing.T) {
	script, e := NativeUsageFrom("script.generate", NormalizedUsage{Units: map[string]string{"input_tokens": "260", "output_tokens": "167", "private": "synthetic-private"}})
	if e != nil || script.InputTokens != 260 || script.OutputTokens != 167 || script.ImageCount != 0 {
		t.Fatal(script, e)
	}
	image, e := NativeUsageFrom("image.generate", NormalizedUsage{Units: map[string]string{"image_count": "1"}})
	if e != nil || image.ImageCount != 1 || image.InputTokens != 0 {
		t.Fatal(image, e)
	}
	video, e := NativeUsageFrom("video.image_to_video", NormalizedUsage{Units: map[string]string{"duration": "6", "output_video_duration": "6", "input_video_duration": "0", "video_count": "1", "SR": "720"}})
	if e != nil || video.VideoSeconds != 6 || video.VideoCount != 1 || video.ResolutionTier != 720 {
		t.Fatal(video, e)
	}
	for _, units := range []map[string]string{{"image_count": "0"}, {"image_count": "1.5"}, {"image_count": "1e0"}, {"image_count": "-1"}} {
		if _, e := NativeUsageFrom("image.generate", NormalizedUsage{Units: units}); e == nil {
			t.Fatal("unknown/noncanonical count accepted")
		}
	}
	if _, e := NativeUsageFrom("script.generate", NormalizedUsage{Units: map[string]string{"input_tokens": "260"}}); e == nil {
		t.Fatal("missing output usage accepted")
	}
	if _, e := NativeUsageFrom("video.image_to_video", NormalizedUsage{Units: map[string]string{"duration": "6", "output_video_duration": "6", "input_video_duration": "0", "video_count": "1", "SR": "480"}}); e == nil {
		t.Fatal("unselected resolution tier accepted")
	}
}
