package assets

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCloudStoreCannotRelabelLocalBytesAsCloudReplica(t *testing.T) {
	local, err := NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"oss", "r2"} {
		if _, err := NewCloudStore(provider, local); err == nil {
			t.Fatalf("local bytes were falsely accepted as a %s replica", provider)
		}
	}
	if _, err = NewCloudStore("local-development", local); !errors.Is(err, ErrInvalidProvider) {
		t.Fatalf("unsupported provider was accepted: %v", err)
	}
}

func TestFinalSnapshotIsIndependentOfRewrittenStagingObject(t *testing.T) {
	store, e := NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if e != nil {
		t.Fatal(e)
	}
	stage := "00000000-0000-0000-0000-000000000001"
	final := "00000000-0000-0000-0000-000000000002"
	if _, _, e = store.Write(stage, bytes.NewReader([]byte("abc"))); e != nil {
		t.Fatal("staging write missing", e)
	}
	hash, size, e := store.Snapshot(stage, final)
	if e != nil || hash != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" || size != 3 {
		t.Fatal("snapshot lost bytes", hash, size, e)
	}
	stagePath, e := store.Path(stage)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(stagePath, []byte("replacement"), 0600); e != nil {
		t.Fatal(e)
	}
	path, e := store.Path(final)
	if e != nil {
		t.Fatal(e)
	}
	got, e := os.ReadFile(path)
	if e != nil || string(got) != "abc" {
		t.Fatal("staging rewrite changed final snapshot", string(got), e)
	}
	if _, _, e = store.Write(final, bytes.NewReader([]byte("overwrite"))); e == nil {
		t.Fatal("final object could be overwritten")
	}
	if _, _, e = store.Write("../escape", bytes.NewReader([]byte("x"))); e == nil {
		t.Fatal("client path escaped private directory")
	}
}
