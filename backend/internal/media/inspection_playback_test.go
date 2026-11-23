package media

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

func TestInspectionPlaybackUsesWholeOutputOrCompleteOpeningShots(t *testing.T) {
	for _, tc := range []struct {
		name          string
		shots         []int64
		duration, end int64
	}{
		{"short", []int64{6000, 6000}, 12000, 12000},
		{"exact target", []int64{8000, 12000}, 20000, 20000},
		{"complete prefix", []int64{8000, 10000, 12000}, 30000, 18000},
		{"exclude partial first shot", []int64{22000, 8000}, 30000, 0},
		{"use measured ending", []int64{12000}, 12025, 12025},
		{"trailing container duration beyond target", []int64{8000, 12000}, 20025, 8000},
		{"encoded cut rounds down", []int64{9010, 20990}, 30000, 9000},
		{"encoded cut rounds up", []int64{9030, 20970}, 30000, 9040},
		{"nominal cut beyond target", []int64{20010, 9990}, 30000, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wid := kernel.NewID()
			m := CompositionManifest{Schema: 1, WorkspaceID: wid, Output: CompositionSpec{Width: 64, Height: 64, FPS: 25}}
			for _, duration := range tc.shots {
				file := filevault.ReadyFileVersion{WorkspaceID: wid, FileID: kernel.NewID(), VersionID: kernel.NewID(), SHA256: strings.Repeat("a", 64), Kind: "video", ByteSize: 128}
				m.Shots = append(m.Shots, CompositionShot{File: file, DurationMS: duration, Fit: "contain"})
				m.Output.DurationMS += duration
			}
			plan, err := CompileComposition(m, CompositionLimits{MaxDurationMS: 600000, MaxWidth: 64, MaxHeight: 64, MaxInputs: 4, MaxCaptionBytes: 1})
			if err != nil {
				t.Fatal(err)
			}
			window, err := PlanInspectionPlayback(plan, tc.duration, 20000)
			if err != nil || window.StartMS != 0 || window.EndMS != tc.end || window.Full != (tc.end == tc.duration) {
				t.Fatal(window, err)
			}
		})
	}
}

func TestInspectionPlaybackPrefixOnIsolatedLongComposition(t *testing.T) {
	image := compositionImage(t)
	manifest, limits := compositionFixture()
	manifest.Output.DurationMS = 30000
	inputs := make(map[string][]byte)
	bind := func(file filevault.ReadyFileVersion, raw []byte) filevault.ReadyFileVersion {
		sha := sha256.Sum256(raw)
		file.SHA256, file.ByteSize = hex.EncodeToString(sha[:]), int64(len(raw))
		inputs[file.VersionID] = raw
		return file
	}
	opening := bind(manifest.Shots[0].File, compositionMovieDuration(t, image, "blue", "12.4"))
	ending := bind(manifest.Shots[1].File, compositionMovieDuration(t, image, "red", "12.4"))
	audio := bind(manifest.Tracks[0].File, compositionPCM())
	manifest.Shots = []CompositionShot{
		{File: opening, DurationMS: 8000, Fit: "contain"},
		{File: opening, DurationMS: 10000, Fit: "contain"},
		{File: ending, DurationMS: 12000, Fit: "contain"},
	}
	manifest.Tracks = []CompositionTrack{
		{File: audio, AtMS: 17000, DurationMS: 1000, GainMilli: 1000},
		{File: audio, AtMS: 19000, DurationMS: 1000, GainMilli: 1000},
	}
	manifest.Captions = []CompositionCaption{{StartMS: 17000, EndMS: 18000, Text: "样品 A"}}
	plan, err := CompileComposition(manifest, limits)
	if err != nil {
		t.Fatal(err)
	}
	cfg := CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "inspection"), Image: image, Timeout: 30 * time.Second, MaxInputBytes: 8 << 20, MaxOutputBytes: 8 << 20, TemporaryBytes: 16 << 20,
		Source: func(_ context.Context, file filevault.ReadyFileVersion) ([]byte, error) {
			return inputs[file.VersionID], nil
		}}
	renderer, err := NewCompositionRenderer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	output, err := renderer.Render(context.Background(), kernel.NewID(), kernel.NewID(), plan)
	if err != nil {
		t.Fatal(err)
	}
	duration := int64(math.Round(output.Metadata().DurationSeconds * 1000))
	window, err := PlanInspectionPlayback(plan, duration, 20000)
	if err != nil || duration != 30000 || window != (InspectionWindow{EndMS: 18000}) {
		t.Fatal("inspection must stop at the final complete opening shot", duration, window, err)
	}
	raw, err := output.Read()
	if err != nil {
		t.Fatal(err)
	}
	pcm := decodeCompositionOutput(t, image, raw, "-map", "0:a", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	peak := func(start, end int) int {
		if len(pcm) < end*16 {
			t.Fatal("decoded audio does not reach the selected interval")
		}
		maxSample := 0
		for i := start * 16; i < end*16; i += 2 {
			sample := int(int16(binary.LittleEndian.Uint16(pcm[i : i+2])))
			maxSample = max(maxSample, sample, -sample)
		}
		return maxSample
	}
	if peak(17200, 17800) < 1000 || peak(18400, 18700) > 20 || peak(19200, 19800) < 1000 {
		t.Fatal("opening and ending must retain their separate audible cues in the original output")
	}
	frame := func(at string) (centerRed, centerBlue byte, captionPixels int) {
		pixels := decodeCompositionOutput(t, image, raw, "-ss", at, "-map", "0:v", "-frames:v", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
		if len(pixels) != 128*72*3 {
			t.Fatal("incorrect decoded frame size", len(pixels))
		}
		center := (36*128 + 64) * 3
		for i := 0; i < len(pixels); i += 3 {
			if pixels[i] > 200 && pixels[i+1] > 200 && pixels[i+2] > 200 {
				captionPixels++
			}
		}
		return pixels[center], pixels[center+2], captionPixels
	}
	red, blue, caption := frame("17.5")
	if blue < 160 || red > 75 || caption < 10 {
		t.Fatal("opening interval lost its second shot or burned-in caption", red, blue, caption)
	}
	red, blue, caption = frame("18.0")
	if red < 160 || blue > 75 || caption != 0 {
		t.Fatal("inspection endpoint does not separate the unreviewed third shot", red, blue, caption)
	}
}
