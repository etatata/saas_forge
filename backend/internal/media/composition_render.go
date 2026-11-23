package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

type CompositionRenderConfig struct {
	Directory, Image                              string
	Timeout                                       time.Duration
	MaxInputBytes, MaxOutputBytes, TemporaryBytes int64
	Source                                        func(context.Context, filevault.ReadyFileVersion) ([]byte, error)
	// ObserveTiming receives inclusive durations for fixed phase names.
	ObserveTiming func(phase string, duration time.Duration) `json:"-"`
}
type CompositionRenderer struct {
	config    CompositionRenderConfig
	container string
}

func (r *CompositionRenderer) phase(name string) func() {
	observe := r.config.ObserveTiming
	if observe == nil {
		return func() {}
	}
	start := time.Now()
	return func() { observe(name, time.Since(start)) }
}

type compositionCheckpoint struct {
	Schema                                       int
	WorkspaceID, WorkVersionID, CreatorID, Image string
	InputDigest, SpecDigest                      string
	FileID, FileVersionID, ValidationID          string
	SHA256                                       string
	ByteSize                                     int64
}

// RenderedComposition is issued only after an isolated, complete decode and a
// match against the frozen specification. It exposes no host path or URL.
type RenderedComposition struct {
	checkpoint compositionCheckpoint
	path       string
	metadata   filevault.Media
}

func (r RenderedComposition) File() filevault.ReadyFileVersion {
	c := r.checkpoint
	return filevault.ReadyFileVersion{WorkspaceID: c.WorkspaceID, FileID: c.FileID, VersionID: c.FileVersionID, SHA256: c.SHA256, ByteSize: c.ByteSize, Kind: "video"}
}
func (r RenderedComposition) Metadata() filevault.Media { return r.metadata }
func (r RenderedComposition) CreatorID() string         { return r.checkpoint.CreatorID }
func (r RenderedComposition) WorkVersionID() string     { return r.checkpoint.WorkVersionID }
func (r RenderedComposition) ValidationID() string      { return r.checkpoint.ValidationID }
func (r RenderedComposition) SpecDigest() string        { return r.checkpoint.SpecDigest }
func (r RenderedComposition) Read() ([]byte, error) {
	c := r.checkpoint
	if r.path == "" || !workDigest.MatchString(c.SHA256) || c.ByteSize < 1 || c.ByteSize > filevault.MaxBytes {
		return nil, ErrUnavailable
	}
	return readCompositionFile(r.path, c.SHA256, c.ByteSize)
}

// Validate lets filevault verify a copy of the exact sealed output; it cannot be
// used to approve arbitrary bytes, a different file, or a forged zero result.
func (r RenderedComposition) Validate(ctx context.Context, path, mime string) (filevault.Media, error) {
	if ctx.Err() != nil || mime != "video/mp4" || r.path == "" || r.metadata.Kind != "video" {
		return filevault.Media{}, ErrUnavailable
	}
	if _, err := r.Read(); err != nil {
		return filevault.Media{}, err
	}
	if _, err := readCompositionFile(path, r.checkpoint.SHA256, r.checkpoint.ByteSize); err != nil {
		return filevault.Media{}, err
	}
	return r.metadata, nil
}
func NewCompositionRenderer(cfg CompositionRenderConfig) (*CompositionRenderer, error) {
	if !filepath.IsAbs(cfg.Directory) || strings.ContainsAny(cfg.Directory, ",\r\n") || !strings.HasPrefix(cfg.Image, "sha256:") ||
		!workDigest.MatchString(strings.TrimPrefix(cfg.Image, "sha256:")) || cfg.Timeout <= 0 || cfg.Timeout > 24*time.Hour ||
		cfg.MaxInputBytes < 1 || cfg.MaxOutputBytes < 1 || cfg.MaxOutputBytes > filevault.MaxBytes || cfg.TemporaryBytes < 1 || cfg.Source == nil {
		return nil, kernel.ErrInvalid
	}
	if err := os.MkdirAll(cfg.Directory, 0700); err != nil {
		return nil, ErrUnavailable
	}
	info, err := os.Lstat(cfg.Directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, ErrUnavailable
	}
	resolved, err := filepath.EvalSymlinks(cfg.Directory)
	if err != nil || strings.ContainsAny(resolved, ",\r\n") {
		return nil, ErrUnavailable
	}
	cfg.Directory = resolved
	return &CompositionRenderer{config: cfg}, nil
}
func readCompositionFile(path, digest string, size int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size || size < 1 || size > filevault.MaxBytes {
		return nil, ErrUnavailable
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, size+1))
	if err != nil || int64(len(raw)) != size || compositionDigest(raw) != digest {
		return nil, ErrUnavailable
	}
	return raw, nil
}
func compositionSyncFile(path string, raw []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return ErrUnavailable
	}
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	closed := f.Close()
	if err == nil {
		err = closed
	}
	if err != nil {
		return ErrUnavailable
	}
	return nil
}
func syncCompositionDirectory(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return ErrUnavailable
	}
	defer f.Close()
	if f.Sync() != nil {
		return ErrUnavailable
	}
	return nil
}
func saveCompositionCheckpoint(dir string, c compositionCheckpoint) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return ErrUnavailable
	}
	temp := filepath.Join(dir, "checkpoint-"+kernel.NewID()+".tmp")
	defer os.Remove(temp)
	if err := compositionSyncFile(temp, raw); err != nil {
		return err
	}
	if os.Rename(temp, filepath.Join(dir, "checkpoint.json")) != nil {
		return ErrUnavailable
	}
	return syncCompositionDirectory(dir)
}
func lockComposition(ctx context.Context, path string) (*os.File, error) {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, ErrUnavailable
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, ErrUnavailable
	}
	for ctx.Err() == nil {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			f.Close()
			return nil, ErrUnavailable
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	f.Close()
	return nil, ErrUnavailable
}

var compositionInputDirectory = regexp.MustCompile(`^inputs-[0-9]+$`)

func cleanCompositionStaging(dir, version string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ErrUnavailable
	}
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(dir, name)
		if compositionInputDirectory.MatchString(name) && entry.IsDir() {
			marker, err := os.ReadFile(filepath.Join(path, ".composition-staging"))
			children, readErr := os.ReadDir(path)
			if readErr != nil {
				return ErrUnavailable
			}
			if len(children) == 0 || (err == nil && string(marker) == version) {
				if os.RemoveAll(path) != nil {
					return ErrUnavailable
				}
			}
		} else if strings.HasSuffix(name, ".tmp") {
			id := ""
			if strings.HasPrefix(name, "output-") {
				id = strings.TrimSuffix(strings.TrimPrefix(name, "output-"), ".tmp")
			}
			if strings.HasPrefix(name, "checkpoint-") {
				id = strings.TrimSuffix(strings.TrimPrefix(name, "checkpoint-"), ".tmp")
			}
			if workID.MatchString(id) {
				info, err := entry.Info()
				if err != nil {
					return ErrUnavailable
				}
				if info.Mode().IsRegular() && os.Remove(path) != nil {
					return ErrUnavailable
				}
			}
		}
	}
	return nil
}

func (r *CompositionRenderer) Render(parent context.Context, version, creator string, p CompositionPlan) (RenderedComposition, error) {
	if r == nil || !workID.MatchString(version) || !workID.MatchString(creator) || len(p.canonical) == 0 || parent.Err() != nil {
		return RenderedComposition{}, kernel.ErrInvalid
	}
	defer r.phase("render.total")()
	ctx, cancel := context.WithTimeout(parent, r.config.Timeout)
	defer cancel()
	m := p.Manifest()
	dir := filepath.Join(r.config.Directory, version)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return RenderedComposition{}, ErrUnavailable
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return RenderedComposition{}, ErrUnavailable
	}
	if err := syncCompositionDirectory(r.config.Directory); err != nil {
		return RenderedComposition{}, err
	}
	lock, err := lockComposition(ctx, filepath.Join(dir, ".lock"))
	if err != nil {
		return RenderedComposition{}, err
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); _ = lock.Close() }()
	// All invocations for this version share one recoverable container identity.
	// The private directory lock excludes live owners before orphan cleanup.
	scoped := *r
	r = &scoped
	r.container = compositionContainerName(r.config.Directory, version)
	if err := r.removeContainer(ctx, r.container); err != nil {
		return RenderedComposition{}, err
	}
	c := compositionCheckpoint{Schema: 1, WorkspaceID: m.WorkspaceID, WorkVersionID: version, CreatorID: creator, Image: r.config.Image, InputDigest: p.InputDigest(), SpecDigest: p.SpecDigest()}
	checkpoint := filepath.Join(dir, "checkpoint.json")
	if raw, err := os.ReadFile(checkpoint); err == nil {
		var old compositionCheckpoint
		if len(raw) > 16384 || json.Unmarshal(raw, &old) != nil {
			return RenderedComposition{}, ErrUnavailable
		}
		if old.Schema != c.Schema || old.WorkspaceID != c.WorkspaceID || old.WorkVersionID != version || old.CreatorID != creator || old.Image != c.Image || old.InputDigest != c.InputDigest || old.SpecDigest != c.SpecDigest {
			return RenderedComposition{}, kernel.ErrConflict
		}
		if !workID.MatchString(old.FileID) || !workID.MatchString(old.FileVersionID) || !workID.MatchString(old.ValidationID) {
			return RenderedComposition{}, ErrUnavailable
		}
		c = old
	} else if !errors.Is(err, os.ErrNotExist) {
		return RenderedComposition{}, ErrUnavailable
	} else {
		c.FileID, c.FileVersionID, c.ValidationID = kernel.NewID(), kernel.NewID(), kernel.NewID()
		if err := saveCompositionCheckpoint(dir, c); err != nil {
			return RenderedComposition{}, err
		}
	}
	if err := cleanCompositionStaging(dir, version); err != nil {
		return RenderedComposition{}, err
	}
	output := filepath.Join(dir, "output.mp4")
	if info, err := os.Lstat(output); err == nil {
		if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > r.config.MaxOutputBytes {
			return RenderedComposition{}, ErrUnavailable
		}
		raw, err := os.ReadFile(output)
		if err != nil {
			return RenderedComposition{}, ErrUnavailable
		}
		hash := compositionDigest(raw)
		if c.SHA256 != "" && (c.SHA256 != hash || c.ByteSize != int64(len(raw))) {
			return RenderedComposition{}, ErrUnavailable
		}
		metadata, err := r.verifyOutput(ctx, output, m.Output)
		if err != nil {
			return RenderedComposition{}, err
		}
		c.SHA256, c.ByteSize = hash, int64(len(raw))
		if err := saveCompositionCheckpoint(dir, c); err != nil {
			return RenderedComposition{}, err
		}
		return RenderedComposition{checkpoint: c, path: output, metadata: metadata}, nil
	} else if !errors.Is(err, os.ErrNotExist) || c.SHA256 != "" {
		return RenderedComposition{}, ErrUnavailable
	}
	inputDir, err := os.MkdirTemp(dir, "inputs-")
	if err != nil {
		return RenderedComposition{}, ErrUnavailable
	}
	defer os.RemoveAll(inputDir)
	if err := compositionSyncFile(filepath.Join(inputDir, ".composition-staging"), []byte(version)); err != nil {
		return RenderedComposition{}, err
	}
	files := []filevault.ReadyFileVersion{}
	for _, shot := range m.Shots {
		files = append(files, shot.File)
	}
	for _, track := range m.Tracks {
		files = append(files, track.File)
	}
	remaining := r.config.MaxInputBytes
	for n, fact := range files {
		if ctx.Err() != nil || fact.ByteSize > remaining {
			return RenderedComposition{}, ErrUnavailable
		}
		remaining -= fact.ByteSize
		path := filepath.Join(inputDir, fmt.Sprintf("source-%d", n))
		if err := r.stageInput(ctx, path, fact); err != nil {
			return RenderedComposition{}, err
		}
		finishProbe := r.phase("input.probe")
		probe, err := r.probe(ctx, path)
		finishProbe()
		if err != nil {
			return RenderedComposition{}, err
		}
		var start, duration int64
		if n < len(m.Shots) {
			start, duration = m.Shots[n].StartMS, m.Shots[n].DurationMS
		} else {
			track := m.Tracks[n-len(m.Shots)]
			start, duration = track.StartMS, track.DurationMS
		}
		if !validCompositionSource(probe, fact.Kind, start, duration) {
			return RenderedComposition{}, filevault.ErrMediaInvalid
		}
		finishDecode := r.phase("input.decode")
		err = r.decode(ctx, path)
		finishDecode()
		if err != nil {
			return RenderedComposition{}, err
		}
	}
	for n, caption := range m.Captions {
		if err := compositionSyncFile(filepath.Join(inputDir, fmt.Sprintf("caption-%d", n)), []byte(caption.Text)); err != nil {
			return RenderedComposition{}, err
		}
	}
	graph := compositionFilters(m)
	if err := compositionSyncFile(filepath.Join(inputDir, "filters"), []byte(graph)); err != nil {
		return RenderedComposition{}, err
	}
	args := []string{"-hide_banner", "-nostdin", "-v", "error", "-xerror", "-max_alloc", "67108864", "-filter_complex_threads", "1"}
	for n := range files {
		args = append(args, "-protocol_whitelist", "file,pipe", "-threads", "1", "-i", fmt.Sprintf("/input/source-%d", n))
	}
	args = append(args, "-filter_complex_script", "/input/filters", "-map", "[vout]")
	if m.Output.Audio {
		args = append(args, "-map", "[aout]", "-c:a", "aac", "-b:a", "128k", "-ar", "48000", "-ac", "2")
	} else {
		args = append(args, "-an")
	}
	args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "18", "-bf", "0", "-threads", "1", "-pix_fmt", "yuv420p", "-fs", strconv.FormatInt(r.config.MaxOutputBytes, 10))
	finishEncode := r.phase("encode")
	raw, err := r.run(ctx, inputDir, "/input", "/usr/local/bin/dianying-compose", r.config.MaxOutputBytes, args...)
	finishEncode()
	if err != nil {
		return RenderedComposition{}, fmt.Errorf("composition encoding: %w", err)
	}
	temp := filepath.Join(dir, "output-"+kernel.NewID()+".tmp")
	defer os.Remove(temp)
	if int64(len(raw)) > r.config.MaxOutputBytes || len(raw) < 1 {
		return RenderedComposition{}, filevault.ErrMediaInvalid
	}
	if err := compositionSyncFile(temp, raw); err != nil {
		return RenderedComposition{}, err
	}
	metadata, err := r.verifyOutput(ctx, temp, m.Output)
	if err != nil {
		return RenderedComposition{}, fmt.Errorf("output validation: %w", err)
	}
	if ctx.Err() != nil {
		return RenderedComposition{}, ErrUnavailable
	}
	if os.Rename(temp, output) != nil || syncCompositionDirectory(dir) != nil {
		return RenderedComposition{}, ErrUnavailable
	}
	c.SHA256, c.ByteSize = compositionDigest(raw), int64(len(raw))
	if err := saveCompositionCheckpoint(dir, c); err != nil {
		return RenderedComposition{}, err
	}
	return RenderedComposition{checkpoint: c, path: output, metadata: metadata}, nil
}
func (r *CompositionRenderer) stageInput(ctx context.Context, path string, fact filevault.ReadyFileVersion) error {
	defer r.phase("input.stage")()
	raw, err := r.config.Source(ctx, fact)
	if err != nil {
		return ErrUnavailable
	}
	if int64(len(raw)) != fact.ByteSize || compositionDigest(raw) != fact.SHA256 {
		return filevault.ErrMediaInvalid
	}
	if err := compositionSyncFile(path, raw); err != nil {
		return ErrUnavailable
	}
	return nil
}

func compositionSeconds(ms int64) string { return fmt.Sprintf("%d.%03d", ms/1000, ms%1000) }
func compositionFilters(m CompositionManifest) string {
	var b strings.Builder
	frames := compositionShotFrames(m)
	for n, shot := range m.Shots {
		fit := "decrease"
		if shot.Fit == "cover" {
			fit = "increase"
		}
		fmt.Fprintf(&b, "[%d:v]setpts=PTS-STARTPTS,trim=start=%s:duration=%s,setpts=PTS-STARTPTS,scale=%d:%d:force_original_aspect_ratio=%s:force_divisible_by=2,", n, compositionSeconds(shot.StartMS), compositionSeconds(shot.DurationMS), m.Output.Width, m.Output.Height, fit)
		if shot.Fit == "cover" {
			fmt.Fprintf(&b, "crop=%d:%d,", m.Output.Width, m.Output.Height)
		} else {
			fmt.Fprintf(&b, "pad=%d:%d:(ow-iw)/2:(oh-ih)/2:color=black,", m.Output.Width, m.Output.Height)
		}
		fmt.Fprintf(&b, "setsar=1,fps=%d,tpad=stop_mode=clone:stop_duration=1,trim=end_frame=%d,settb=AVTB,setpts=N/(%d*TB),format=yuv420p[v%d];", m.Output.FPS, frames[n], m.Output.FPS, n)
	}
	for n := range m.Shots {
		fmt.Fprintf(&b, "[v%d]", n)
	}
	fmt.Fprintf(&b, "concat=n=%d:v=1:a=0[vcat];", len(m.Shots))
	last := "vcat"
	for n, caption := range m.Captions {
		fmt.Fprintf(&b, "[%s]drawtext=fontfile=/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc:textfile=/input/caption-%d:expansion=none:fontcolor=white:fontsize=%d:box=1:boxcolor=black@0.6:boxborderw=4:x=(w-text_w)/2:y=h-text_h-8:enable='gte(t,%s)*lt(t,%s)'[caption%d];", last, n, max(12, m.Output.Height/18), compositionSeconds(caption.StartMS), compositionSeconds(caption.EndMS), n)
		last = fmt.Sprintf("caption%d", n)
	}
	fmt.Fprintf(&b, "[%s]null[vout]", last)
	if m.Output.Audio {
		b.WriteString(";")
		for n, track := range m.Tracks {
			fmt.Fprintf(&b, "[%d:a]asetpts=PTS-STARTPTS,atrim=start=%s:duration=%s,asetpts=PTS-STARTPTS,aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo,volume=%d.%03d,adelay=%d:all=1[a%d];", len(m.Shots)+n, compositionSeconds(track.StartMS), compositionSeconds(track.DurationMS), track.GainMilli/1000, track.GainMilli%1000, track.AtMS, n)
		}
		fmt.Fprintf(&b, "anullsrc=r=48000:cl=stereo,atrim=duration=%s[base];[base]", compositionSeconds(m.Output.DurationMS))
		for n := range m.Tracks {
			fmt.Fprintf(&b, "[a%d]", n)
		}
		fmt.Fprintf(&b, "amix=inputs=%d:normalize=0:dropout_transition=0,atrim=duration=%s,asetpts=PTS-STARTPTS[aout]", len(m.Tracks)+1, compositionSeconds(m.Output.DurationMS))
	}
	return b.String()
}

type compositionOutput struct {
	bytes.Buffer
	limit int64
}

func (b *compositionOutput) Write(p []byte) (int, error) {
	if int64(len(p)) > b.limit-int64(b.Len()) {
		return 0, ErrUnavailable
	}
	return b.Buffer.Write(p)
}
func compositionContainerName(directory, version string) string {
	return "dianying-compose-" + compositionDigest([]byte(filepath.Clean(directory) + ":" + version))[:48]
}
func (r *CompositionRenderer) removeContainer(ctx context.Context, name string) error {
	defer r.phase("docker.cleanup")()
	cleanup, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	command := exec.CommandContext(cleanup, "docker", "rm", "-f", name)
	command.WaitDelay = time.Second
	// Docker rm returns success even when this exact name does not exist.
	if command.Run() != nil {
		return ErrUnavailable
	}
	return nil
}
func (r *CompositionRenderer) run(ctx context.Context, path, target, program string, limit int64, args ...string) ([]byte, error) {
	name := r.container
	if name == "" {
		name = "dianying-compose-" + kernel.NewID()
	}
	budget := r.config.Timeout
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < budget {
		budget = time.Until(deadline)
	}
	if budget <= 0 {
		return nil, errors.Join(ErrUnavailable, ctx.Err())
	}
	seconds := strconv.FormatInt(int64(math.Ceil(budget.Seconds())), 10)
	cmdArgs := []string{"run", "--rm", "--init", "--pull=never", "--name", name, "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges:true", "--memory=256m", "--memory-swap=256m", "--cpus=1", "--pids-limit=32", "--user", strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid()), "--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=" + strconv.FormatInt(r.config.TemporaryBytes, 10), "--mount", "type=bind,source=" + path + ",target=" + target + ",readonly", r.config.Image, "timeout", "-s", "KILL", seconds, program}
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.CommandContext(ctx, "docker", cmdArgs...)
	cmd.WaitDelay = time.Second
	stdout, stderr := &compositionOutput{limit: limit}, &compositionOutput{limit: 16384}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	var report func()
	defer func() {
		if report != nil {
			report()
		}
	}()
	autoRemoved := false
	defer func() {
		if !autoRemoved {
			_ = r.removeContainer(context.Background(), name)
		}
	}()
	var err error
	if observe := r.config.ObserveTiming; observe == nil {
		err = cmd.Run()
	} else {
		start := time.Now()
		err = cmd.Start()
		started := time.Now()
		waited := err == nil
		if waited {
			err = cmd.Wait()
		}
		finished := time.Now()
		report = func() {
			observe("docker.cli_start", started.Sub(start))
			if waited {
				// Includes daemon work, tool execution and automatic removal.
				observe("docker.wait", finished.Sub(started))
			}
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, errors.Join(ErrUnavailable, ctx.Err())
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && (exit.ExitCode() == 1 || exit.ExitCode() == 69) {
			return nil, filevault.ErrMediaInvalid
		}
		return nil, ErrUnavailable
	}
	autoRemoved = true
	return stdout.Bytes(), nil
}

type compositionProbe struct {
	Streams []struct {
		Type          string `json:"codec_type"`
		Codec         string `json:"codec_name"`
		PixelFormat   string `json:"pix_fmt"`
		Width, Height int
		Rate          string `json:"avg_frame_rate"`
		SampleRate    string `json:"sample_rate"`
		Channels      int
		Start         string `json:"start_time"`
		Duration      string `json:"duration"`
		Frames        string `json:"nb_read_frames"`
	} `json:"streams"`
	Format struct {
		Name     string `json:"format_name"`
		Duration string `json:"duration"`
	} `json:"format"`
}

func (r *CompositionRenderer) probe(ctx context.Context, path string) (compositionProbe, error) {
	raw, err := r.run(ctx, path, "/composition-file", "ffprobe", 128<<10, "-v", "error", "-max_alloc", "67108864", "-protocol_whitelist", "file,pipe", "-probesize", "33554432", "-analyzeduration", "5000000", "-count_frames", "-show_streams", "-show_format", "-of", "json", "/composition-file")
	if err != nil {
		return compositionProbe{}, err
	}
	var out compositionProbe
	if json.Unmarshal(raw, &out) != nil {
		return out, filevault.ErrMediaInvalid
	}
	return out, nil
}
func compositionNumber(s string) float64 {
	parts := strings.Split(s, "/")
	v, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return math.NaN()
	}
	if len(parts) == 2 {
		d, err := strconv.ParseFloat(parts[1], 64)
		if err != nil || d == 0 {
			return math.NaN()
		}
		v /= d
	} else if len(parts) > 2 {
		return math.NaN()
	}
	return v
}
func validCompositionSource(p compositionProbe, kind string, start, duration int64) bool {
	seconds := compositionNumber(p.Format.Duration)
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 || seconds*1000+1 < float64(start+duration) || len(p.Streams) < 1 || len(p.Streams) > 2 {
		return false
	}
	video, audio := 0, 0
	for _, s := range p.Streams {
		span := compositionNumber(s.Duration)
		if math.IsNaN(span) {
			startAt := compositionNumber(s.Start)
			if math.IsNaN(startAt) {
				startAt = 0
			}
			span = seconds - startAt
		}
		switch s.Type {
		case "video":
			if s.Codec != "h264" || s.Width < 1 || s.Width > 4096 || s.Height < 1 || s.Height > 4096 || (kind == "video" && span*1000+1 < float64(start+duration)) {
				return false
			}
			video++
		case "audio":
			if (s.Codec != "pcm_s16le" && s.Codec != "aac") || (kind == "audio" && span*1000+1 < float64(start+duration)) {
				return false
			}
			audio++
		default:
			return false
		}
	}
	return (kind == "video" && video == 1 && strings.Contains(p.Format.Name, "mp4")) || (kind == "audio" && video == 0 && audio == 1 && (p.Format.Name == "wav" || strings.Contains(p.Format.Name, "mp4")))
}
func (r *CompositionRenderer) decode(ctx context.Context, path string) error {
	_, err := r.run(ctx, path, "/composition-file", "ffmpeg", 16384, "-hide_banner", "-nostdin", "-v", "error", "-xerror", "-err_detect", "explode", "-max_alloc", "67108864", "-protocol_whitelist", "file,pipe", "-threads", "1", "-i", "/composition-file", "-map", "0", "-threads", "1", "-f", "null", "-")
	return err
}
func (r *CompositionRenderer) verifyOutput(ctx context.Context, path string, spec CompositionSpec) (filevault.Media, error) {
	defer r.phase("output.verify")()
	finishProbe := r.phase("output.probe")
	p, err := r.probe(ctx, path)
	finishProbe()
	if err != nil {
		return filevault.Media{}, err
	}
	duration := compositionNumber(p.Format.Duration)
	if !strings.Contains(p.Format.Name, "mp4") || math.IsNaN(duration) || math.IsInf(duration, 0) || math.Abs(duration-float64(spec.DurationMS)/1000) > math.Max(1/float64(spec.FPS), 0.05) {
		return filevault.Media{}, filevault.ErrMediaInvalid
	}
	video, audio := 0, 0
	for _, s := range p.Streams {
		start := compositionNumber(s.Start)
		if math.IsNaN(start) || math.IsInf(start, 0) || math.Abs(start) > 1024.0/48000+0.002 {
			return filevault.Media{}, filevault.ErrMediaInvalid
		}
		switch s.Type {
		case "video":
			rate := compositionNumber(s.Rate)
			frames, frameErr := strconv.ParseInt(s.Frames, 10, 64)
			if s.Codec != "h264" || s.PixelFormat != "yuv420p" || s.Width != spec.Width || s.Height != spec.Height || math.IsNaN(rate) || math.IsInf(rate, 0) || math.Abs(rate-float64(spec.FPS)) > 0.001 || frameErr != nil || frames != (spec.DurationMS*int64(spec.FPS)+500)/1000 {
				return filevault.Media{}, filevault.ErrMediaInvalid
			}
			video++
		case "audio":
			if s.Codec != "aac" || s.SampleRate != "48000" || s.Channels != 2 {
				return filevault.Media{}, filevault.ErrMediaInvalid
			}
			audio++
		default:
			return filevault.Media{}, filevault.ErrMediaInvalid
		}
	}
	expectedAudio := 0
	if spec.Audio {
		expectedAudio = 1
	}
	if video != 1 || audio != expectedAudio {
		return filevault.Media{}, filevault.ErrMediaInvalid
	}
	finishDecode := r.phase("output.decode")
	err = r.decode(ctx, path)
	finishDecode()
	if err != nil {
		return filevault.Media{}, err
	}
	return filevault.Media{Kind: "video", ContentType: "video/mp4", Width: spec.Width, Height: spec.Height, DurationSeconds: duration, Streams: video + audio}, nil
}
