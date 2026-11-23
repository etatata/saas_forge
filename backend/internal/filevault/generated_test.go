package filevault

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

type generatedValidator struct{ reject bool }

func (v generatedValidator) Validate(context.Context, string, string) (Media, error) {
	if v.reject {
		return Media{}, ErrMediaInvalid
	}
	return Media{Kind: "video", ContentType: "video/mp4", Width: 128, Height: 72, DurationSeconds: 2, Streams: 2}, nil
}

type interruptedGeneratedCopy struct{ first bool }

func (r *interruptedGeneratedCopy) Read(p []byte) (int, error) {
	if r.first {
		os.Exit(77)
	}
	r.first = true
	return copy(p, "partial private output"), nil
}

func TestGeneratedFileRecoversAfterProcessDiesDuringCopy(t *testing.T) {
	if os.Getenv("TEST_COMPOSITION_COPY_CHILD") == "1" {
		objects, err := NewLocalStore(os.Getenv("TEST_COMPOSITION_COPY_DIRECTORY"))
		if err != nil {
			t.Fatal(err)
		}
		_, _, _ = objects.writeGenerated(context.Background(), os.Getenv("TEST_COMPOSITION_COPY_VERSION"), &interruptedGeneratedCopy{})
		t.Fatal("copy did not terminate")
	}
	directory := filepath.Join(t.TempDir(), "objects")
	objects, err := NewLocalStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	id := GeneratedIdentity{WorkspaceID: kernel.NewID(), CreatorID: kernel.NewID(), FileID: kernel.NewID(), VersionID: kernel.NewID()}
	command := exec.Command(os.Args[0], "-test.run=^TestGeneratedFileRecoversAfterProcessDiesDuringCopy$")
	command.Env = append(os.Environ(), "TEST_COMPOSITION_COPY_CHILD=1", "TEST_COMPOSITION_COPY_DIRECTORY="+directory, "TEST_COMPOSITION_COPY_VERSION="+id.VersionID)
	var exit *exec.ExitError
	if err := command.Run(); !errors.As(err, &exit) || exit.ExitCode() != 77 {
		t.Fatal("copy fault did not run", err)
	}
	if _, err := objects.Path(id.VersionID); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial copy acquired final identity", err)
	}
	_, err = ValidateGenerated(context.Background(), objects, generatedValidator{}, id, bytes.NewReader([]byte("complete original checkpoint")))
	if err != nil {
		t.Fatal("original checkpoint could not repair abandoned copy", err)
	}
}

var _ io.Reader = (*interruptedGeneratedCopy)(nil)

type generatedMemory struct{ records []GeneratedRecord }

func (s *generatedMemory) DBNow(context.Context) (time.Time, error) {
	return time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC), nil
}
func (s *generatedMemory) FindGenerated(_ context.Context, wid, version string) (GeneratedRecord, bool, error) {
	for _, r := range s.records {
		if r.WorkspaceID == wid && r.VersionID == version {
			return r, true, nil
		}
	}
	return GeneratedRecord{}, false, nil
}
func (s *generatedMemory) InsertGenerated(_ context.Context, r GeneratedRecord) error {
	s.records = append(s.records, r)
	return nil
}

func TestGeneratedFileRequiresValidatedExactBytesAndReusesStableIdentity(t *testing.T) {
	objects, err := NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	id := GeneratedIdentity{WorkspaceID: kernel.NewID(), CreatorID: kernel.NewID(), FileID: kernel.NewID(), VersionID: kernel.NewID()}
	ctx := context.Background()
	body := []byte("synthetic bytes; decoder is exercised separately")
	file, err := ValidateGenerated(ctx, objects, generatedValidator{}, id, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	store := &generatedMemory{}
	first, err := RegisterGeneratedTx(ctx, store, file)
	if err != nil || first.VersionID != id.VersionID || first.ByteSize != int64(len(body)) {
		t.Fatal("generated identity missing", err)
	}
	again, err := ValidateGenerated(ctx, objects, generatedValidator{}, id, bytes.NewReader(body))
	if err != nil {
		t.Fatal("checkpoint object could not be reused", err)
	}
	second, err := RegisterGeneratedTx(ctx, store, again)
	if err != nil || first != second || len(store.records) != 1 {
		t.Fatal("registration replay duplicated exact file", err)
	}
	if _, err := ValidateGenerated(ctx, objects, generatedValidator{}, id, bytes.NewReader([]byte("different"))); err == nil {
		t.Fatal("existing object overwritten")
	}
	if _, err := RegisterGeneratedTx(ctx, store, GeneratedFile{}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("unvalidated token registered", err)
	}
	id.VersionID = kernel.NewID()
	id.FileID = kernel.NewID()
	if _, err := ValidateGenerated(ctx, objects, generatedValidator{reject: true}, id, bytes.NewReader(body)); !errors.Is(err, ErrMediaInvalid) {
		t.Fatal("decoder failure ignored", err)
	}
}

type generatedImageValidator struct{ video bool }

func (v generatedImageValidator) Validate(_ context.Context, _ string, kind string) (Media, error) {
	if kind != "image/png" {
		return Media{}, ErrMediaInvalid
	}
	if v.video {
		return Media{Kind: "video", ContentType: "video/mp4", Width: 928, Height: 1664, Streams: 1}, nil
	}
	return Media{Kind: "image", ContentType: "image/png", Width: 928, Height: 1664, Streams: 1}, nil
}
func TestGeneratedImageRegistersDecodedExactVersionAndRejectsVideo(t *testing.T) {
	objects, e := NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if e != nil {
		t.Fatal(e)
	}
	id := GeneratedIdentity{WorkspaceID: kernel.NewID(), CreatorID: kernel.NewID(), FileID: kernel.NewID(), VersionID: kernel.NewID()}
	data := []byte("synthetic image bytes; isolated decoder tested independently")
	ctx := context.Background()
	if _, e := ValidateGeneratedImage(ctx, objects, generatedImageValidator{video: true}, id, bytes.NewReader(data)); !errors.Is(e, ErrMediaInvalid) {
		t.Fatal("video accepted as generated image", e)
	}
	image, e := ValidateGeneratedImage(ctx, objects, generatedImageValidator{}, id, bytes.NewReader(data))
	if e != nil {
		t.Fatal(e)
	}
	m := &generatedMemory{}
	first, e := RegisterGeneratedTx(ctx, m, image)
	if e != nil || first.Kind != "image" || first.VersionID != id.VersionID {
		t.Fatal(first, e)
	}
	again, e := RegisterGeneratedTx(ctx, m, image)
	if e != nil || again != first || len(m.records) != 1 {
		t.Fatal("image replay changed identity", e)
	}
}
