package filevault

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mediaImage(t *testing.T) string {
	t.Helper()
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("TEST_MEDIA_IMAGE not set; run scripts/test-database.sh")
	}
	return image
}
func TestIsolatedValidatorDecodesRealPNGAndRejectsDisguisedOrTruncatedMedia(t *testing.T) {
	image := mediaImage(t)
	v := DockerValidator{Image: image}
	raw := pngInput(t)
	path := filepath.Join(t.TempDir(), "input")
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	got, e := v.Validate(context.Background(), path, "image/png")
	if e != nil || got.Kind != "image" || got.Width != 32 || got.Height != 16 {
		t.Fatal("isolated PNG validation failed", got, e)
	}
	if _, e = v.Validate(context.Background(), path, "video/mp4"); !errors.Is(e, ErrMediaInvalid) {
		t.Fatal("declared MIME mismatch reached ready", e)
	}
	if e = os.WriteFile(path, raw[:len(raw)/2], 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = v.Validate(context.Background(), path, "image/png"); !errors.Is(e, ErrMediaInvalid) {
		t.Fatal("truncated PNG accepted", e)
	}
	if e = os.WriteFile(path, []byte("<svg onload='alert(1)'/>"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = v.Validate(context.Background(), path, "image/png"); !errors.Is(e, ErrMediaInvalid) {
		t.Fatal("active image markup accepted", e)
	}
}
func TestIsolatedValidatorRejectsPNGTruncatedInsideImageData(t *testing.T) {
	v := DockerValidator{Image: mediaImage(t)}
	picture := image.NewRGBA(image.Rect(0, 0, 480, 300))
	noise := rand.New(rand.NewPCG(4, 6))
	for i := range picture.Pix {
		picture.Pix[i] = byte(noise.IntN(256))
	}
	var encoded bytes.Buffer
	if e := png.Encode(&encoded, picture); e != nil {
		t.Fatal(e)
	}
	raw := encoded.Bytes()
	path := filepath.Join(t.TempDir(), "input")
	if e := os.WriteFile(path, raw[:len(raw)*6/10], 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := v.Validate(context.Background(), path, "image/png"); !errors.Is(e, ErrMediaInvalid) {
		t.Fatal("PNG truncated inside image data was not rejected as invalid media", e)
	}
}
func TestIsolatedValidatorDecodesRealPCMAndH264Files(t *testing.T) {
	image := mediaImage(t)
	v := DockerValidator{Image: image}
	dir := t.TempDir()
	wav := filepath.Join(dir, "audio.wav")
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16036))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	for _, n := range []uint16{1, 1} {
		_ = binary.Write(&b, binary.LittleEndian, n)
	}
	for _, n := range []uint32{8000, 16000} {
		_ = binary.Write(&b, binary.LittleEndian, n)
	}
	for _, n := range []uint16{2, 16} {
		_ = binary.Write(&b, binary.LittleEndian, n)
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16000))
	b.Write(make([]byte, 16000))
	if e := os.WriteFile(wav, b.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	got, e := v.Validate(context.Background(), wav, "audio/wav")
	if e != nil || got.Kind != "audio" || got.DurationSeconds < 0.99 || got.DurationSeconds > 1.01 {
		t.Fatal("PCM WAV validation failed", got, e)
	}
	movie := filepath.Join(dir, "video.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	data, e := v.run(ctx, wav, "ffmpeg", "-v", "error", "-filter_threads", "1", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=10", "-t", "1", "-an", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "-")
	if e != nil {
		t.Fatal("synthetic video fixture unavailable", e)
	}
	if e = os.WriteFile(movie, data, 0600); e != nil {
		t.Fatal(e)
	}

	got, e = v.Validate(context.Background(), movie, "video/mp4")
	if e != nil || got.Kind != "video" || got.Width != 64 || got.Height != 64 || got.DurationSeconds < 0.9 {
		t.Fatal("H264 validation failed", got, e)
	}
}
func TestValidatorUnavailableNeverFallsBackToHostDecoder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image")
	raw := pngInput(t)
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := (DockerValidator{Image: "unapproved-tag:latest"}).Validate(context.Background(), path, "image/png"); !errors.Is(e, ErrUnavailable) {
		t.Fatal("unfixed image reference or unavailable runtime accepted", e)
	}
}

func TestIsolatedValidatorDecodesRealJPEG(t *testing.T) {
	validator := DockerValidator{Image: mediaImage(t)}
	var encoded bytes.Buffer
	if e := jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 20, 12)), nil); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "image")
	if e := os.WriteFile(path, encoded.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	got, e := validator.Validate(context.Background(), path, "image/jpeg")
	if e != nil || got.Kind != "image" || got.Width != 20 || got.Height != 12 {
		t.Fatal("isolated JPEG validation failed", got, e)
	}
}

func pngInput(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 32, 16))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
