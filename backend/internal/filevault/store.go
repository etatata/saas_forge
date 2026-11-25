package filevault

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"saasforge.local/backend/internal/filevault/port"
	"saasforge.local/backend/internal/filevault/storage"
)

type LocalStore struct{ directory string }

var objectKey = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (s *LocalStore) Provider() string { return "local-development" }

// CloudStore keeps unvalidated bytes local. Only Publish sends a validated
// snapshot to an independent OSS/R2 client, then checks the actual readback.
type CloudStore struct {
	provider string
	backend  ObjectStore
	remote   port.Remote
}

func NewCloudStore(provider string, backend ObjectStore, remote ...port.Remote) (*CloudStore, error) {
	if provider != "oss" && provider != "r2" {
		return nil, ErrInvalidProvider
	}
	if backend == nil {
		return nil, ErrUnavailable
	}
	if backend.Provider() != "local-development" || len(remote) != 1 || remote[0] == nil || remote[0].Provider() != provider {
		return nil, ErrInvalidProvider
	}
	return &CloudStore{provider: provider, backend: backend, remote: remote[0]}, nil
}

func (s *CloudStore) Provider() string { return s.provider }
func (s *CloudStore) Write(key string, input io.Reader) (string, int64, error) {
	return s.backend.Write(key, input)
}
func (s *CloudStore) Snapshot(source, key string) (string, int64, error) {
	return s.backend.Snapshot(source, key)
}
func (s *CloudStore) Path(key string) (string, error) { return s.backend.Path(key) }

func (s *CloudStore) Publish(ctx context.Context, key, hash string, size int64, guard port.WriteGuard) (port.Location, error) {
	if guard == nil {
		return port.Location{}, ErrUnavailable
	}
	path, err := s.backend.Path(key)
	if err != nil {
		return port.Location{}, ErrUnavailable
	}
	file, err := os.Open(path)
	if err != nil {
		return port.Location{}, ErrUnavailable
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, MaxBytes+1))
	sum := sha256.Sum256(raw)
	if err != nil || size < 1 || size > MaxBytes || int64(len(raw)) != size || hex.EncodeToString(sum[:]) != hash {
		return port.Location{}, storage.ErrIntegrity
	}
	if err = s.remote.Probe(ctx); err != nil {
		return port.Location{}, err
	}
	expected := port.Receipt{SHA256: hash, Size: size}
	result, err := s.remote.PutNew(ctx, key, raw, guard)
	if err != nil && !errors.Is(err, storage.ErrExists) {
		return storage.Location{}, err
	}
	if err == nil && result != expected {
		return port.Location{}, storage.ErrIntegrity
	}
	got, receipt, err := s.remote.Get(ctx, key)
	if err != nil {
		return port.Location{}, err
	}
	if receipt != expected || !bytes.Equal(got, raw) {
		return port.Location{}, storage.ErrIntegrity
	}
	return s.remote.Location(key)
}

func NewLocalStore(directory string) (*LocalStore, error) {
	if !filepath.IsAbs(directory) {
		return nil, errors.New("asset directory must be absolute")
	}
	if e := os.MkdirAll(directory, 0700); e != nil {
		return nil, e
	}
	info, e := os.Lstat(directory)
	if e != nil {
		return nil, e
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("asset directory must be private and not a symlink")
	}
	return &LocalStore{directory: directory}, nil
}
func (s *LocalStore) Write(key string, input io.Reader) (string, int64, error) {
	if !objectKey.MatchString(key) {
		return "", 0, errors.New("invalid object key")
	}
	root, e := os.OpenRoot(s.directory)
	if e != nil {
		return "", 0, e
	}
	defer root.Close()
	file, e := root.OpenFile(key, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return "", 0, e
	}
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(file, h), io.LimitReader(input, MaxBytes+1))
	if e == nil && n > MaxBytes {
		e = ErrMediaInvalid
	}
	if e == nil {
		e = file.Sync()
	}
	closed := file.Close()
	if e == nil {
		e = closed
	}
	if e != nil {
		_ = root.Remove(key)
		return "", 0, e
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
func (s *LocalStore) Snapshot(source, key string) (string, int64, error) {
	if !objectKey.MatchString(source) {
		return "", 0, errors.New("invalid source object")
	}
	root, e := os.OpenRoot(s.directory)
	if e != nil {
		return "", 0, e
	}
	defer root.Close()
	file, e := root.Open(source)
	if e != nil {
		return "", 0, e
	}
	defer file.Close()
	info, e := file.Stat()
	if e != nil || !info.Mode().IsRegular() {
		return "", 0, errors.New("invalid source object")
	}
	return s.Write(key, file)
}
func (s *LocalStore) Path(key string) (string, error) {
	if !objectKey.MatchString(key) {
		return "", errors.New("invalid object key")
	}
	path := filepath.Join(s.directory, key)
	info, e := os.Lstat(path)
	if e != nil {
		return "", e
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("object must be a regular file")
	}
	return path, nil
}
