package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

func compositionImage(t *testing.T) string {
	t.Helper()
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("TEST_MEDIA_IMAGE not set; run scripts/test-database.sh")
	}
	return image
}
func compositionMovie(t *testing.T, image, color string) []byte {
	t.Helper()
	return compositionMovieDuration(t, image, color, "1.5")
}

func compositionMovieDuration(t *testing.T, image, color, duration string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	args := []string{"run", "--rm", "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges:true", "--memory=256m", "--cpus=1", "--pids-limit=32", image, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=" + color + ":s=64x64:r=10", "-t", duration, "-an", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1"}
	b, err := exec.CommandContext(ctx, "docker", args...).Output()
	if err != nil {
		t.Fatal("synthetic source creation failed", err)
	}
	return b
}
func compositionPCM() []byte {
	var b bytes.Buffer
	const samples = 12000
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+samples*2))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	for _, v := range []uint16{1, 1} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	for _, v := range []uint32{8000, 16000} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	for _, v := range []uint16{2, 16} {
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(samples*2))
	for n := 0; n < samples; n++ {
		_ = binary.Write(&b, binary.LittleEndian, int16(12000*math.Sin(2*math.Pi*440*float64(n)/8000)))
	}
	return b.Bytes()
}
func renderFixture(t *testing.T) (CompositionPlan, CompositionRenderConfig, map[string][]byte) {
	t.Helper()
	image := compositionImage(t)
	m, limits := compositionFixture()
	data := map[string][]byte{}
	for n, color := range []string{"red", "blue"} {
		raw := compositionMovie(t, image, color)
		sum := sha256.Sum256(raw)
		m.Shots[n].File.SHA256 = hex.EncodeToString(sum[:])
		m.Shots[n].File.ByteSize = int64(len(raw))
		data[m.Shots[n].File.VersionID] = raw
	}
	raw := compositionPCM()
	sum := sha256.Sum256(raw)
	m.Tracks[0].File.SHA256 = hex.EncodeToString(sum[:])
	m.Tracks[0].File.ByteSize = int64(len(raw))
	data[m.Tracks[0].File.VersionID] = raw
	plan, err := CompileComposition(m, limits)
	if err != nil {
		t.Fatal(err)
	}
	cfg := CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "checkpoints"), Image: image, Timeout: 30 * time.Second, MaxInputBytes: 32 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 16 << 20,
		Source: func(_ context.Context, f filevault.ReadyFileVersion) ([]byte, error) {
			return bytes.Clone(data[f.VersionID]), nil
		}}
	return plan, cfg, data
}

// A replay must reuse the exact output identity and bytes after the caller loses
// its publication transaction; it must not fetch or render sources again.
func TestCompositionRenderProducesConfirmedMediaAndRecoversCheckpoint(t *testing.T) {
	plan, cfg, _ := renderFixture(t)
	timings := map[string]int{}
	cfg.ObserveTiming = func(phase string, elapsed time.Duration) {
		if elapsed < 0 {
			t.Errorf("negative composition duration for %s", phase)
		}
		timings[phase]++
	}
	renderer, err := NewCompositionRenderer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	version, creator := kernel.NewID(), kernel.NewID()
	first, err := renderer.Render(context.Background(), version, creator, plan)
	if err != nil {
		t.Fatal("isolated composition failed", err)
	}
	for phase, count := range map[string]int{
		"render.total": 1, "input.stage": 3, "input.probe": 3, "input.decode": 3, "encode": 1,
		"output.probe": 1, "output.decode": 1, "output.verify": 1,
		"docker.cli_start": 9, "docker.wait": 9, "docker.cleanup": 1,
	} {
		if timings[phase] != count {
			t.Errorf("timing %s recorded %d times, want %d", phase, timings[phase], count)
		}
	}
	ref := first.File()
	if ref.WorkspaceID != plan.Manifest().WorkspaceID || ref.Kind != "video" || ref.ByteSize < 1 || first.Metadata().Width != 128 || first.Metadata().Height != 72 || first.Metadata().Streams != 2 {
		t.Fatal("output specification missing")
	}
	before, err := first.Read()
	if err != nil {
		t.Fatal(err)
	}
	pcm := decodeCompositionOutput(t, cfg.Image, before, "-map", "0:a", "-ac", "1", "-ar", "8000", "-f", "s16le", "pipe:1")
	energy := func(start, end int) float64 {
		if len(pcm) < end*2 {
			t.Fatal("audio timeline shorter than declared output")
		}
		var total float64
		for n := start; n < end; n++ {
			v := int16(binary.LittleEndian.Uint16(pcm[n*2 : n*2+2]))
			total += float64(v) * float64(v)
		}
		return math.Sqrt(total / float64(end-start))
	}
	if energy(0, 2000) > 20 || energy(6000, 8000) < 300 || energy(14000, 15000) > 20 {
		t.Fatal("audio trim or timeline placement changed")
	}
	white := func(at string) int {
		pixels := decodeCompositionOutput(t, cfg.Image, before, "-ss", at, "-map", "0:v", "-frames:v", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
		count := 0
		for n := 0; n+2 < len(pixels); n += 3 {
			if pixels[n] > 200 && pixels[n+1] > 200 && pixels[n+2] > 200 {
				count++
			}
		}
		return count
	}
	if white("0.1") != 0 || white("0.75") < 10 {
		t.Fatal("caption rendering or time window changed")
	}
	cfg.Source = func(context.Context, filevault.ReadyFileVersion) ([]byte, error) {
		t.Error("checkpoint recovery fetched sources")
		return nil, errors.New("unavailable")
	}
	restored, err := NewCompositionRenderer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	clear(timings)
	again, err := restored.Render(context.Background(), version, creator, plan)
	if err != nil || again.File() != ref {
		t.Fatal("recovery created another file identity", err)
	}
	if timings["encode"] != 0 || timings["input.stage"] != 0 || timings["output.verify"] != 1 {
		t.Errorf("checkpoint timing does not distinguish real output revalidation from encoding: %v", timings)
	}
	after, err := again.Read()
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("checkpoint bytes changed", err)
	}
	changed := plan.Manifest()
	changed.Captions[0].Text = "changed input"
	_, limits := compositionFixture()
	other, err := CompileComposition(changed, limits)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restored.Render(context.Background(), version, creator, other); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("same work version accepted a changed manifest", err)
	}
	if _, err := restored.Render(context.Background(), version, kernel.NewID(), plan); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("checkpoint changed creator", err)
	}
	if err := os.WriteFile(filepath.Join(cfg.Directory, version, "output.mp4"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := restored.Render(context.Background(), version, creator, plan); err == nil {
		t.Fatal("corrupt checkpoint was accepted or silently replaced")
	}
}

func decodeCompositionOutput(t *testing.T, image string, raw []byte, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := []string{"run", "--rm", "-i", "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges:true", "--memory=256m", "--cpus=1", "--pids-limit=32", image, "ffmpeg", "-v", "error", "-i", "pipe:0", "-threads", "1"}
	command = append(command, args...)
	cmd := exec.CommandContext(ctx, "docker", command...)
	cmd.Stdin = bytes.NewReader(raw)
	data, err := cmd.Output()
	if err != nil {
		t.Fatal("independent output decode failed", err)
	}
	return data
}

func TestCompositionRenderRejectsMismatchedSourceAndMaliciousBytes(t *testing.T) {
	for _, malicious := range []bool{false, true} {
		t.Run(map[bool]string{false: "wrong-digest", true: "playlist"}[malicious], func(t *testing.T) {
			plan, cfg, data := renderFixture(t)
			m := plan.Manifest()
			bad := []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nhttp://127.0.0.1/private\n")
			data[m.Shots[0].File.VersionID] = bad
			if malicious {
				sum := sha256.Sum256(bad)
				m.Shots[0].File.SHA256 = hex.EncodeToString(sum[:])
				m.Shots[0].File.ByteSize = int64(len(bad))
				_, limits := compositionFixture()
				var err error
				plan, err = CompileComposition(m, limits)
				if err != nil {
					t.Fatal(err)
				}
			}
			r, err := NewCompositionRenderer(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.Render(context.Background(), kernel.NewID(), kernel.NewID(), plan); err == nil {
				t.Fatal("unsafe input rendered")
			}
		})
	}
}

func TestCompositionRenderRequiresPrivateDirectoryPinnedImageAndFiniteBudgets(t *testing.T) {
	for _, change := range []func(*CompositionRenderConfig){
		func(c *CompositionRenderConfig) { c.Image = "media:latest" }, func(c *CompositionRenderConfig) { c.Directory = "relative" },
		func(c *CompositionRenderConfig) { c.Timeout = 0 }, func(c *CompositionRenderConfig) { c.MaxInputBytes = 0 }, func(c *CompositionRenderConfig) { c.MaxOutputBytes = 0 },
		func(c *CompositionRenderConfig) { c.TemporaryBytes = 0 }, func(c *CompositionRenderConfig) { c.Source = nil },
	} {
		cfg := CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "private"), Image: "sha256:" + hex.EncodeToString(make([]byte, 32)), Timeout: time.Second, MaxInputBytes: 32 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 16 << 20, Source: func(context.Context, filevault.ReadyFileVersion) ([]byte, error) { return nil, nil }}
		change(&cfg)
		if _, err := NewCompositionRenderer(cfg); err == nil {
			t.Fatal("unsafe renderer configuration accepted")
		}
	}
}

func TestCompositionRenderEnforcesBudgetsAndCancellationWithoutPublishing(t *testing.T) {
	plan, base, _ := renderFixture(t)
	for _, scenario := range []string{"input-budget", "output-budget", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			cfg := base
			cfg.Directory = filepath.Join(t.TempDir(), "checkpoints")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch scenario {
			case "input-budget":
				cfg.MaxInputBytes = 1
				cfg.Source = func(context.Context, filevault.ReadyFileVersion) ([]byte, error) {
					t.Fatal("source fetched beyond input budget")
					return nil, nil
				}
			case "output-budget":
				cfg.MaxOutputBytes = 128
			case "cancelled":
				cancel()
			}
			r, err := NewCompositionRenderer(cfg)
			if err != nil {
				t.Fatal(err)
			}
			version := kernel.NewID()
			if _, err := r.Render(ctx, version, kernel.NewID(), plan); err == nil {
				t.Fatal("bounded failure published an output")
			}
			if _, err := os.Lstat(filepath.Join(cfg.Directory, version, "output.mp4")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed output was finalized", err)
			}
			staging, err := filepath.Glob(filepath.Join(cfg.Directory, version, "inputs-*"))
			if err != nil || len(staging) != 0 {
				t.Fatal("failed render retained private staging", err)
			}
		})
	}
}

func TestCompositionRecoveryRemovesOnlyOwnedAbandonedStaging(t *testing.T) {
	plan, cfg, _ := renderFixture(t)
	r, err := NewCompositionRenderer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	version, creator := kernel.NewID(), kernel.NewID()
	first, err := r.Render(context.Background(), version, creator, plan)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cfg.Directory, version)
	abandoned := filepath.Join(dir, "inputs-123456")
	if err := os.Mkdir(abandoned, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(abandoned, ".composition-staging"), []byte(version), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(abandoned, "source-0"), []byte("old private input"), 0600); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(dir, "output-"+kernel.NewID()+".tmp")
	if err := os.WriteFile(partial, []byte("partial output"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "operator-note"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	again, err := r.Render(context.Background(), version, creator, plan)
	if err != nil || again.File() != first.File() {
		t.Fatal("recovery lost completed output", err)
	}
	for _, path := range []string{abandoned, partial} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("owned abandoned staging remained", err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "operator-note")); err != nil {
		t.Fatal("recovery deleted unrelated file", err)
	}
}

func TestCompositionSubframeShotsKeepFinalBlueShot(t *testing.T) {
	plan, cfg, _ := renderFixture(t)
	m := plan.Manifest()
	red, blue := m.Shots[0], m.Shots[1]
	red.StartMS, blue.StartMS = 0, 0
	red.DurationMS, blue.DurationMS = 150, 150
	m.Shots = []CompositionShot{red, red, red, blue}
	m.Output.DurationMS = 600
	m.Output.Audio = false
	m.Tracks = nil
	m.Captions = nil
	_, limits := compositionFixture()
	plan, err := CompileComposition(m, limits)
	if err != nil {
		t.Fatal(err)
	}
	r, err := NewCompositionRenderer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.Render(context.Background(), kernel.NewID(), kernel.NewID(), plan)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := result.Read()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "-i", "--pull=never", "--network=none", "--read-only", cfg.Image, "ffmpeg", "-v", "error", "-i", "pipe:0", "-map", "0:v", "-vf", "scale=1:1", "-threads", "1", "-pix_fmt", "rgb24", "-f", "rawvideo", "pipe:1")
	cmd.Stdin = bytes.NewReader(raw)
	pixels, err := cmd.Output()
	if err != nil {
		t.Fatal("independent frame decode failed", err)
	}
	if len(pixels) != 18 || pixels[17] <= pixels[15] {
		t.Fatal("last shot was lost or timeline gained frames")
	}
}

func TestCompositionRecoveryReapsOwnedOrphanContainer(t *testing.T) {
	plan, cfg, _ := renderFixture(t)
	version := kernel.NewID()
	r, err := NewCompositionRenderer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	name := compositionContainerName(r.config.Directory, version)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--pull=never", "--name", name, "--network=none", "--read-only", cfg.Image, "sleep", "60").Run(); err != nil {
		t.Fatal("orphan fixture failed", err)
	}
	defer exec.Command("docker", "rm", "-f", name).Run()
	if _, err := r.Render(ctx, version, kernel.NewID(), plan); err != nil {
		t.Fatal("orphan prevented checkpoint recovery", err)
	}
	if err := exec.CommandContext(ctx, "docker", "inspect", name).Run(); err == nil {
		t.Fatal("orphan survived recovery")
	}
}

func TestCompositionContainerHasIndependentWallDeadline(t *testing.T) {
	image := compositionImage(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "source")
	if err := os.WriteFile(path, []byte("unused source"), 0600); err != nil {
		t.Fatal(err)
	}
	r := &CompositionRenderer{config: CompositionRenderConfig{Image: image, Timeout: time.Second, TemporaryBytes: 1 << 20}}
	// The outer context outlives the container's own budget: a host crash must
	// not be necessary to activate its independent timer.
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := r.run(ctx, path, "/composition-file", "sleep", 128, "60"); err == nil {
		t.Fatal("unbounded program unexpectedly succeeded")
	}
	if time.Since(start) >= 3*time.Second || ctx.Err() != nil {
		t.Fatal("container relied on host deadline")
	}
}
