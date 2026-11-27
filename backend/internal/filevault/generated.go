package filevault

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"syscall"
	"time"

	"saasforge.local/backend/internal/kernel"
)

type GeneratedIdentity struct{ WorkspaceID, CreatorID, FileID, VersionID string }
type GeneratedRecord struct {
	GeneratedIdentity
	StorageKey, SHA256 string
	ByteSize           int64
	Media              Media
	CreatedAt          time.Time
}
type GeneratedFile struct {
	record    GeneratedRecord
	validated bool
}
type GeneratedStore interface {
	DBNow(context.Context) (time.Time, error)
	FindGenerated(context.Context, string, string) (GeneratedRecord, bool, error)
	InsertGenerated(context.Context, GeneratedRecord) error
}

// ValidateGenerated fixes bytes under a server-allocated immutable version key.
// It is not an upload endpoint or authorization; the registered producer supplies
// current source/lease/license gates, and RegisterGeneratedTx joins its result tx.
func ValidateGenerated(ctx context.Context, objects *LocalStore, validator Validator, id GeneratedIdentity, content io.Reader) (GeneratedFile, error) {
	return validateGenerated(ctx, objects, validator, id, content, "video/mp4")
}

// ValidateGeneratedImage uses the same immutable object and registration path,
// with the image decoder contract instead of pretending a PNG is a video.
func ValidateGeneratedImage(ctx context.Context, objects *LocalStore, validator Validator, id GeneratedIdentity, content io.Reader) (GeneratedFile, error) {
	return validateGenerated(ctx, objects, validator, id, content, "image/png")
}
func validateGenerated(ctx context.Context, objects *LocalStore, validator Validator, id GeneratedIdentity, content io.Reader, contentType string) (GeneratedFile, error) {
	if objects == nil || validator == nil || content == nil || ctx.Err() != nil {
		return GeneratedFile{}, ErrUnavailable
	}
	for _, value := range []string{id.WorkspaceID, id.CreatorID, id.FileID, id.VersionID} {
		if !objectKey.MatchString(value) {
			return GeneratedFile{}, kernel.ErrInvalid
		}
	}
	raw, err := io.ReadAll(io.LimitReader(content, MaxBytes+1))
	if err != nil || len(raw) < 1 || int64(len(raw)) > MaxBytes {
		return GeneratedFile{}, ErrMediaInvalid
	}
	hash := sha256.Sum256(raw)
	digest := hex.EncodeToString(hash[:])
	size := int64(len(raw))
	got, n, err := objects.writeGenerated(ctx, id.VersionID, bytes.NewReader(raw))
	if errors.Is(err, os.ErrExist) {
		if _, err = ReadVerified(objects, id.VersionID, digest, size); err != nil {
			return GeneratedFile{}, ErrUnavailable
		}
	} else if err != nil || got != digest || n != size {
		return GeneratedFile{}, ErrUnavailable
	}
	path, err := objects.Path(id.VersionID)
	if err != nil {
		return GeneratedFile{}, ErrUnavailable
	}
	media, err := validator.Validate(ctx, path, contentType)
	if err != nil {
		return GeneratedFile{}, err
	}
	valid := media.Kind == "video" && contentType == "video/mp4" && media.DurationSeconds > 0 && media.Streams >= 1 && media.Streams <= 2
	if contentType == "image/png" {
		valid = media.Kind == "image" && media.DurationSeconds == 0 && media.Streams == 1
	}
	if ctx.Err() != nil || !valid || media.ContentType != contentType || media.Width < 1 || media.Height < 1 {
		return GeneratedFile{}, ErrMediaInvalid
	}
	if _, err := ReadVerified(objects, id.VersionID, digest, size); err != nil {
		return GeneratedFile{}, ErrUnavailable
	}
	return GeneratedFile{validated: true, record: GeneratedRecord{GeneratedIdentity: id, StorageKey: id.VersionID, SHA256: digest, ByteSize: size, Media: media}}, nil
}

// The final key is installed only after all bytes are synced. A crashed copy
// leaves one replaceable staging file, never a truncated immutable object.
func (s *LocalStore) writeGenerated(ctx context.Context, key string, input io.Reader) (string, int64, error) {
	if !objectKey.MatchString(key) {
		return "", 0, kernel.ErrInvalid
	}
	root, err := os.OpenRoot(s.directory)
	if err != nil {
		return "", 0, ErrUnavailable
	}
	defer root.Close()
	lockName, staging := key+".generated.lock", key+".generated.tmp"
	if info, err := root.Lstat(lockName); err == nil && !info.Mode().IsRegular() {
		return "", 0, ErrUnavailable
	}
	lock, err := root.OpenFile(lockName, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return "", 0, ErrUnavailable
	}
	defer lock.Close()
	for {
		if ctx.Err() != nil {
			return "", 0, ErrUnavailable
		}
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			return "", 0, ErrUnavailable
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	if info, err := root.Lstat(staging); err == nil {
		if !info.Mode().IsRegular() || root.Remove(staging) != nil {
			return "", 0, ErrUnavailable
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", 0, ErrUnavailable
	}
	file, err := root.OpenFile(staging, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", 0, ErrUnavailable
	}
	defer root.Remove(staging)
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(input, MaxBytes+1))
	if err == nil && (n < 1 || n > MaxBytes || ctx.Err() != nil) {
		err = ErrMediaInvalid
	}
	if err == nil {
		err = file.Sync()
	}
	closed := file.Close()
	if err != nil || closed != nil {
		return "", 0, ErrUnavailable
	}
	if err := root.Link(staging, key); err != nil {
		return "", 0, err
	}
	directory, err := root.Open(".")
	if err != nil {
		return "", 0, ErrUnavailable
	}
	defer directory.Close()
	if directory.Sync() != nil {
		return "", 0, ErrUnavailable
	}
	return hex.EncodeToString(hash.Sum(nil)), n, nil
}
func RegisterGeneratedTx(ctx context.Context, store GeneratedStore, file GeneratedFile) (ReadyFileVersion, error) {
	if !file.validated || store == nil {
		return ReadyFileVersion{}, kernel.ErrInvalid
	}
	r := file.record
	old, found, err := store.FindGenerated(ctx, r.WorkspaceID, r.VersionID)
	if err != nil {
		return ReadyFileVersion{}, err
	}
	if found {
		a, b := old, r
		a.CreatedAt, b.CreatedAt = time.Time{}, time.Time{}
		if a != b {
			return ReadyFileVersion{}, kernel.ErrConflict
		}
	} else {
		r.CreatedAt, err = store.DBNow(ctx)
		if err != nil {
			return ReadyFileVersion{}, err
		}
		if r.CreatedAt.IsZero() {
			return ReadyFileVersion{}, kernel.ErrInvalid
		}
		if err := store.InsertGenerated(ctx, r); err != nil {
			return ReadyFileVersion{}, err
		}
	}
	return ReadyFileVersion{WorkspaceID: r.WorkspaceID, FileID: r.FileID, VersionID: r.VersionID, SHA256: r.SHA256, ByteSize: r.ByteSize, Kind: r.Media.Kind}, nil
}

// Record exposes only the validated immutable file facts to a registered
// producer's staging transaction; it does not register or publish the file.
func (f GeneratedFile) Record() (GeneratedRecord, error) {
	if !f.validated {
		return GeneratedRecord{}, kernel.ErrInvalid
	}
	return f.record, nil
}
