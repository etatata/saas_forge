package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestImportSourceMustBeARegularLocalMediaFile(t *testing.T) {
	dir := t.TempDir()
	wav := filepath.Join(dir, "tone.WAV")
	if err := os.WriteFile(wav, []byte("RIFF"), 0600); err != nil {
		t.Fatal(err)
	}
	f, contentType, err := openSource(wav)
	if err != nil || contentType != "audio/wav" {
		t.Fatalf("content type=%q err=%v", contentType, err)
	}
	f.Close()
	for _, name := range []string{"cover.png", "cover.jpg", "cover.jpeg"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		f, _, err := openSource(path)
		if err != nil {
			t.Fatalf("%s rejected: %v", name, err)
		}
		f.Close()
	}
	mp4 := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(mp4, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openSource(mp4); err == nil {
		t.Fatal("video accepted as a system asset")
	}
	link := filepath.Join(dir, "link.wav")
	if err := os.Symlink(wav, link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openSource(link); err == nil {
		t.Fatal("symlink accepted")
	}
	if _, _, err := openSource(dir + "/missing.wav"); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, _, err := openSource("relative.wav"); err == nil {
		t.Fatal("relative path accepted")
	}
}

func TestOperatorReferenceIsRequiredAndRecordsTheOSUser(t *testing.T) {
	for _, bad := range []string{"", "  ", "line\nbreak", strings.Repeat("长", 101)} {
		if _, err := operatorRef(bad, "501", "ops"); err == nil {
			t.Fatalf("operator reference %q accepted", bad)
		}
	}
	got, err := operatorRef(" 工单 OPS-12 ", "501", "ops")
	if err != nil || got != "os:501:ops/工单 OPS-12" {
		t.Fatalf("operator=%q err=%v", got, err)
	}
}

func TestScopeFlagsDefaultToClosed(t *testing.T) {
	scope, err := parseScope(false, false, "")
	if err != nil || scope.Browsable || scope.Previewable || len(scope.GenerationPurposes) != 0 {
		t.Fatalf("default scope=%+v err=%v", scope, err)
	}
	scope, err = parseScope(true, true, "marketing")
	if err != nil || !reflect.DeepEqual(scope.GenerationPurposes, []string{"marketing"}) {
		t.Fatalf("scope=%+v err=%v", scope, err)
	}
	if _, err := parseScope(true, true, "marketing,advertising"); err == nil {
		t.Fatal("unsupported generation purpose accepted")
	}
}
