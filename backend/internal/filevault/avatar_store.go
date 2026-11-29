package filevault

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"saasforge.local/backend/internal/kernel"
)

var ErrAvatarUnavailable = errors.New("avatar storage unavailable")

type AvatarStore interface {
	Put(string, []byte) error
	Get(string) ([]byte, error)
	Delete(string) error
}
type LocalAvatarStore struct{ directory string }

var avatarKeyPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.png$`)

func NewLocalAvatarStore(directory string) (*LocalAvatarStore, error) {
	if !filepath.IsAbs(directory) {
		return nil, errors.New("avatar directory must be absolute")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("avatar directory must be private and not a symlink")
	}
	return &LocalAvatarStore{directory: directory}, nil
}
func (s *LocalAvatarStore) Put(key string, data []byte) error {
	if !avatarKeyPattern.MatchString(key) {
		return kernel.ErrInvalid
	}
	root, err := os.OpenRoot(s.directory)
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := root.OpenFile(key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(key)
	}
	return err
}
func (s *LocalAvatarStore) Get(key string) ([]byte, error) {
	if !avatarKeyPattern.MatchString(key) {
		return nil, kernel.ErrNotFound
	}
	root, err := os.OpenRoot(s.directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.Open(key)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1048576 {
		return nil, kernel.ErrNotFound
	}
	return io.ReadAll(io.LimitReader(file, 1048577))
}
func (s *LocalAvatarStore) Delete(key string) error {
	if !avatarKeyPattern.MatchString(key) {
		return kernel.ErrInvalid
	}
	root, err := os.OpenRoot(s.directory)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(key)
}
