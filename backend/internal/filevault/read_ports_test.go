package filevault

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReadHandleIsBuiltFromSemanticFileFact(t *testing.T) {
	store, err := NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	key := "11111111-1111-1111-1111-111111111111"
	raw := []byte("original")
	if _, _, err := store.Write(key, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(raw)
	handle := NewReadHandle(store, FileFact{StorageKey: key, SHA256: hex.EncodeToString(hash[:]), ByteSize: int64(len(raw)), ContentType: "audio/wav"})
	if got, err := handle.Read(); err != nil || !bytes.Equal(got, raw) || handle.ContentType != "audio/wav" {
		t.Fatalf("verified read: %q %v", got, err)
	}
	path, err := store.Path(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, changed := range [][]byte{[]byte("modified"), []byte("short")} {
		if err := os.WriteFile(path, changed, 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := handle.Read(); !errors.Is(err, ErrUnavailable) || len(got) != 0 {
			t.Fatalf("corrupt bytes returned: %q %v", got, err)
		}
	}
}

type testObjectStore struct{}

func (testObjectStore) Provider() string                               { return "local-development" }
func (testObjectStore) Write(string, io.Reader) (string, int64, error) { return "", 0, nil }
func (testObjectStore) Snapshot(string, string) (string, int64, error) { return "", 0, nil }
func (testObjectStore) Path(string) (string, error)                    { return "", nil }
