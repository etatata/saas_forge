package filevault

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"saasforge.local/backend/internal/kernel"
	"time"
)

// PlatformFile is separate from workspace upload/version identities. Its private
// storage key can only originate from the immutable validation path below.
type PlatformFile struct {
	hash, key, contentType string
	size                   int64
	media                  Media
	validated              bool
}

func (f PlatformFile) SHA256() string  { return f.hash }
func (f PlatformFile) ByteSize() int64 { return f.size }

func ValidatePlatform(ctx context.Context, store ObjectStore, validator Validator, content io.Reader, mime, kind string) (PlatformFile, error) {
	out := PlatformFile{}
	if store == nil || validator == nil || store.Provider() != "local-development" {
		return out, ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(content, MaxBytes+1))
	if err != nil || len(raw) < 1 || int64(len(raw)) > MaxBytes {
		return out, kernel.ErrInvalid
	}
	sum := sha256.Sum256(raw)
	out.hash = hex.EncodeToString(sum[:])
	staging, final := kernel.NewID(), kernel.NewID()
	if _, _, err := store.Write(staging, bytes.NewReader(raw)); err != nil {
		return out, ErrUnavailable
	}
	hash, size, err := store.Snapshot(staging, final)
	if err != nil || hash != out.hash || size != int64(len(raw)) {
		return out, ErrUnavailable
	}
	out.key = final
	out.size = size
	path, err := store.Path(final)
	if err != nil {
		return out, ErrUnavailable
	}
	out.media, err = validator.Validate(ctx, path, mime)
	if err != nil {
		return out, err
	}
	if out.media.Kind != kind {
		return out, ErrMediaInvalid
	}
	out.contentType = mime
	out.validated = true
	return out, nil
}

type PlatformFileRecord struct {
	ID            string
	Provider      string
	StorageKey    string
	ContentType   string
	SHA256        string
	ByteSize      int64
	Media         Media
	PolicyVersion string
	CreatedAt     time.Time
}

type PlatformFileStore interface {
	InsertPlatformFile(context.Context, PlatformFileRecord) error
}

func RegisterPlatform(ctx context.Context, store PlatformFileStore, file PlatformFile, at time.Time) (string, error) {
	if !file.validated || !objectKey.MatchString(file.key) || file.hash == "" || file.size < 1 {
		return "", kernel.ErrInvalid
	}
	if store == nil {
		return "", ErrUnavailable
	}
	id := kernel.NewID()
	err := store.InsertPlatformFile(ctx, PlatformFileRecord{ID: id, Provider: "local-development", StorageKey: file.key, ContentType: file.contentType, SHA256: file.hash, ByteSize: file.size, Media: file.media, PolicyVersion: "dev-media-v1", CreatedAt: at})
	return id, err
}
