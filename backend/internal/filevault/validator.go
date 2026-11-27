package filevault

import (
	"bytes"
	"context"
	"saasforge.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type DockerValidator struct{ Image string }

var imageID = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// FFmpeg exits 69 when the decode error rate exceeds its limit, i.e. the input itself
// failed to decode; Docker's own failures use 125-127.
const ffmpegDecodeErrorRateExit = 69

type cappedOutput struct {
	bytes.Buffer
	limit int
}

func (b *cappedOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("media output limit reached")
	}
	return b.Buffer.Write(p)
}
func (v DockerValidator) run(ctx context.Context, path, program string, args ...string) ([]byte, error) {
	name := "saasforge-media-" + kernel.NewID()
	commandArgs := []string{"run", "--rm", "--pull=never", "--name", name, "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges:true", "--memory=256m", "--memory-swap=256m", "--cpus=1", "--pids-limit=32", "--user", strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid()), "--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=16m", "--mount", "type=bind,source=" + path + ",target=/input,readonly", v.Image, program}
	commandArgs = append(commandArgs, args...)
	cmd := exec.CommandContext(ctx, "docker", commandArgs...)
	stdout, stderr := &cappedOutput{limit: 128 * 1024}, &cappedOutput{limit: 16 * 1024}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = exec.CommandContext(cleanup, "docker", "rm", "-f", name).Run()
	}()
	if e := cmd.Run(); e != nil {
		if ctx.Err() != nil {
			return nil, ErrUnavailable
		}
		var exited *exec.ExitError
		if errors.As(e, &exited) && (exited.ExitCode() == 1 || exited.ExitCode() == ffmpegDecodeErrorRateExit) {
			return nil, ErrMediaInvalid
		}
		return nil, ErrUnavailable
	}
	return stdout.Bytes(), nil
}

type probeResult struct {
	Streams []struct {
		Codec       string `json:"codec_name"`
		Type        string `json:"codec_type"`
		Width       int    `json:"width"`
		Height      int    `json:"height"`
		Rate        string `json:"avg_frame_rate"`
		SampleRate  string `json:"sample_rate"`
		Channels    int    `json:"channels"`
		Disposition struct {
			Attached int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
	Format struct {
		Name     string `json:"format_name"`
		Duration string `json:"duration"`
	} `json:"format"`
}

func rate(v string) float64 {
	parts := strings.Split(v, "/")
	n, e := strconv.ParseFloat(parts[0], 64)
	if e != nil {
		return 0
	}
	if len(parts) == 2 {
		d, e := strconv.ParseFloat(parts[1], 64)
		if e != nil || d == 0 {
			return 0
		}
		n /= d
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return n
}
func validateProbe(p probeResult, mime string) (Media, error) {
	m := Media{ContentType: mime, Streams: len(p.Streams)}
	if len(p.Streams) < 1 || len(p.Streams) > 2 {
		return m, ErrMediaInvalid
	}
	video, audio := 0, 0
	for _, stream := range p.Streams {
		if stream.Disposition.Attached != 0 {
			return m, ErrMediaInvalid
		}
		switch stream.Type {
		case "video":
			video++
			if stream.Width < 1 || stream.Height < 1 || stream.Width > 4096 || stream.Height > 4096 {
				return m, ErrMediaInvalid
			}
			m.Width, m.Height = stream.Width, stream.Height
			if (mime == "image/png" && stream.Codec != "png") || (mime == "image/jpeg" && stream.Codec != "mjpeg") || (mime == "video/mp4" && (stream.Codec != "h264" || rate(stream.Rate) <= 0 || rate(stream.Rate) > 60)) {
				return m, ErrMediaInvalid
			}
		case "audio":
			audio++
			sample, e := strconv.Atoi(stream.SampleRate)
			if e != nil || sample < 1 || sample > 48000 || stream.Channels < 1 || stream.Channels > 2 {
				return m, ErrMediaInvalid
			}
			if (mime == "audio/wav" && stream.Codec != "pcm_s16le") || (mime == "video/mp4" && stream.Codec != "aac") {
				return m, ErrMediaInvalid
			}
		default:
			return m, ErrMediaInvalid
		}
	}
	switch mime {
	case "image/png", "image/jpeg":
		m.Kind = "image"
		if video != 1 || audio != 0 {
			return m, ErrMediaInvalid
		}
	case "audio/wav":
		m.Kind = "audio"
		if video != 0 || audio != 1 || p.Format.Name != "wav" {
			return m, ErrMediaInvalid
		}
	case "video/mp4":
		m.Kind = "video"
		if video != 1 || audio > 1 || !strings.Contains(p.Format.Name, "mp4") {
			return m, ErrMediaInvalid
		}
	default:
		return m, ErrMediaInvalid
	}
	if m.Kind != "image" {
		m.DurationSeconds = rate(p.Format.Duration)
		if m.DurationSeconds <= 0 || m.DurationSeconds > 60 {
			return m, ErrMediaInvalid
		}
	}
	return m, nil
}
func (v DockerValidator) Validate(parent context.Context, path, mime string) (Media, error) {
	if !imageID.MatchString(v.Image) {
		return Media{}, ErrUnavailable
	}
	resolved, e := filepath.EvalSymlinks(path)
	if e != nil || !filepath.IsAbs(resolved) || strings.ContainsAny(resolved, ",\n\r") {
		return Media{}, ErrUnavailable
	}
	info, e := os.Lstat(resolved)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > MaxBytes {
		return Media{}, ErrMediaInvalid
	}
	f, e := os.Open(resolved)
	if e != nil {
		return Media{}, ErrUnavailable
	}
	header := make([]byte, 12)
	n, _ := io.ReadFull(f, header)
	f.Close()
	header = header[:n]
	magic := false
	switch mime {
	case "image/png":
		magic = bytes.HasPrefix(header, []byte{137, 80, 78, 71, 13, 10, 26, 10})
	case "image/jpeg":
		magic = bytes.HasPrefix(header, []byte{255, 216, 255})
	case "audio/wav":
		magic = len(header) == 12 && string(header[:4]) == "RIFF" && string(header[8:]) == "WAVE"
	case "video/mp4":
		magic = len(header) == 12 && string(header[4:8]) == "ftyp" && strings.Contains("isom iso2 mp41 mp42 avc1", string(header[8:12]))
	}
	if !magic {
		return Media{}, ErrMediaInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	raw, e := v.run(ctx, resolved, "ffprobe", "-v", "error", "-max_alloc", "67108864", "-protocol_whitelist", "file,pipe", "-probesize", "33554432", "-analyzeduration", "5000000", "-show_streams", "-show_format", "-of", "json", "/input")
	if e != nil {
		return Media{}, e
	}
	var probe probeResult
	if json.Unmarshal(raw, &probe) != nil {
		return Media{}, ErrMediaInvalid
	}
	media, e := validateProbe(probe, mime)
	if e != nil {
		return Media{}, e
	}
	_, e = v.run(ctx, resolved, "ffmpeg", "-hide_banner", "-nostdin", "-v", "error", "-xerror", "-err_detect", "explode", "-max_alloc", "67108864", "-protocol_whitelist", "file,pipe", "-threads", "1", "-i", "/input", "-map", "0", "-threads", "1", "-f", "null", "-")
	if e != nil {
		return Media{}, e
	}
	return media, nil
}
