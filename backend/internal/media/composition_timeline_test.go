package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"testing"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

func TestCompositionTimelineKeepsFractionalEditsIndependentCaptionsAndMixedGains(t *testing.T) {
	base, cfg, _ := renderFixture(t)
	m := base.Manifest()
	m.Shots[0].DurationMS = 650
	m.Shots[1].StartMS = 150
	m.Shots[1].DurationMS = 1350
	voice := m.Tracks[0]
	voice.StartMS = 100
	voice.AtMS = 200
	voice.DurationMS = 1000
	voice.GainMilli = 500
	music := voice
	music.StartMS = 0
	music.AtMS = 0
	music.DurationMS = 1500
	music.GainMilli = 250
	m.Tracks = []CompositionTrack{voice, music}
	m.Captions = []CompositionCaption{{StartMS: 200, EndMS: 1100, Text: "独立跨镜字幕"}}
	_, limits := compositionFixture()
	plan, err := CompileComposition(m, limits)
	if err != nil {
		t.Fatal(err)
	}
	renderer, err := NewCompositionRenderer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	version, creator := kernel.NewID(), kernel.NewID()
	output, err := renderer.Render(context.Background(), version, creator, plan)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := output.Read()
	if err != nil {
		t.Fatal(err)
	}
	pcm := decodeCompositionOutput(t, cfg.Image, raw, "-map", "0:a", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	energy := func(from, to int) float64 {
		if len(pcm) < to*2 {
			t.Fatal("output audio shorter than confirmed editing timeline")
		}
		var sum float64
		for i := from; i < to; i++ {
			v := float64(int16(binary.LittleEndian.Uint16(pcm[2*i : 2*i+2])))
			sum += v * v
		}
		return math.Sqrt(sum / float64(to-from))
	}
	background, mixed, silence := energy(400, 1200), energy(3200, 4800), energy(13600, 14800)
	if background < 500 || mixed/background < 2.6 || mixed/background > 3.4 || silence > 20 {
		t.Fatal("independent gain, source trim, placement or mixing changed", background, mixed, silence)
	}
	white := func(at string) int {
		pixels := decodeCompositionOutput(t, cfg.Image, raw, "-ss", at, "-map", "0:v", "-frames:v", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
		n := 0
		for i := 0; i+2 < len(pixels); i += 3 {
			if pixels[i] > 200 && pixels[i+1] > 200 && pixels[i+2] > 200 {
				n++
			}
		}
		return n
	}
	if white("0.1") != 0 || white("0.8") < 10 || white("1.3") != 0 {
		t.Fatal("caption was snapped to shot boundaries")
	}
	cfg.Source = func(context.Context, filevault.ReadyFileVersion) ([]byte, error) {
		t.Error("same-version recovery fetched inputs")
		return nil, errors.New("unavailable")
	}
	recovered, err := NewCompositionRenderer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	again, err := recovered.Render(context.Background(), version, creator, plan)
	if err != nil || again.File() != output.File() {
		t.Fatal("checkpoint changed file identity", err)
	}
	restored, err := again.Read()
	if err != nil || !bytes.Equal(raw, restored) {
		t.Fatal("checkpoint changed final bytes", err)
	}
}
