package filevault

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// ReadHandle contains an exact recorded byte reference, never a URL or a license
// decision. The caller checks its business gate before and after Read.
type ReadHandle struct {
	store       ObjectStore
	key, hash   string
	size        int64
	ContentType string
}

type FileFact struct {
	StorageKey  string
	SHA256      string
	ByteSize    int64
	ContentType string
}

func NewReadHandle(store ObjectStore, fact FileFact) ReadHandle {
	return ReadHandle{store: store, key: fact.StorageKey, hash: fact.SHA256, size: fact.ByteSize, ContentType: fact.ContentType}
}

func (h ReadHandle) Read() ([]byte, error) { return ReadVerified(h.store, h.key, h.hash, h.size) }
func ReadVerified(store ObjectStore, key, hash string, size int64) ([]byte, error) {
	path, err := store.Path(key)
	if err != nil {
		return nil, ErrUnavailable
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil || int64(len(raw)) > MaxBytes {
		return nil, ErrUnavailable
	}
	sum := sha256.Sum256(raw)
	if int64(len(raw)) != size || hex.EncodeToString(sum[:]) != hash {
		return nil, ErrUnavailable
	}
	return raw, nil
}
