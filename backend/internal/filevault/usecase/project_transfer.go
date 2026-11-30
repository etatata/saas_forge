package usecase

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"saasforge.local/backend/internal/filevault/port"
)

func verifyStream(body io.Reader, size int64, digest string, out io.Writer) error {
	hash := sha256.New()
	count, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(body, size+1))
	if err != nil {
		return err
	}
	if count != size || hex.EncodeToString(hash.Sum(nil)) != digest {
		return ErrIntegrity
	}
	return nil
}

func verifyType(ctx context.Context, f *os.File, kind string) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	var header [512]byte
	n, err := io.ReadFull(f, header[:])
	if err != nil && err != io.ErrUnexpectedEOF {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	switch kind {
	case "image/png", "image/jpeg":
		cfg, format, err := image.DecodeConfig(f)
		if err != nil || "image/"+format != kind || int64(cfg.Width)*int64(cfg.Height) > 32_000_000 {
			return ErrIntegrity
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, _, err = image.Decode(f); err != nil {
			return ErrIntegrity
		}
	case "video/mp4", "video/webm":
		format := "mov"
		if kind == "video/webm" {
			format = "matroska"
		}
		bounded, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(bounded, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", format, "-select_streams", "v:0", "-show_entries", "stream=codec_type", "-of", "csv=p=0", "-i", f.Name())
		output, err := cmd.Output()
		if errors.Is(err, exec.ErrNotFound) {
			return port.ErrUnavailable
		}
		if err != nil || strings.TrimSpace(string(output)) != "video" {
			return ErrIntegrity
		}
	case "application/pdf":
		if !bytes.HasPrefix(header[:n], []byte("%PDF-")) {
			return ErrIntegrity
		}
	case "application/zip":
		if !bytes.HasPrefix(header[:n], []byte("PK\x03\x04")) && !bytes.HasPrefix(header[:n], []byte("PK\x05\x06")) {
			return ErrIntegrity
		}
	case "text/plain":
		if !strings.HasPrefix(http.DetectContentType(header[:n]), "text/plain") {
			return ErrIntegrity
		}
	case "application/octet-stream":
	default:
		return ErrIntegrity
	}
	return nil
}

func (s *ProjectService) Access(ctx context.Context, wid, id, intent string) (*Grant, error) {
	if intent != "preview" && intent != "download" {
		return nil, ErrInput
	}
	f, err := s.Repo.File(ctx, wid, id)
	if err != nil {
		return nil, err
	}
	if f.Status != "ready" || !port.ValidLogicalKey(f.Key) || !hexDigest.MatchString(f.SHA256) {
		return nil, ErrIntegrity
	}
	return s.signed(ctx, 0, func(remote port.ProjectStore) (port.SignedRequest, error) {
		r, err := remote.Open(ctx, f.Key)
		if err != nil {
			return port.SignedRequest{}, err
		}
		defer r.Close()
		if err = verifyStream(r, f.Size, f.SHA256, io.Discard); err != nil {
			return port.SignedRequest{}, err
		}
		if intent == "download" {
			return remote.SignDownload(ctx, f.Key, f.Name, grantLife)
		}
		return remote.SignGet(ctx, f.Key, grantLife)
	})
}
func (s *ProjectService) Delete(ctx context.Context, wid, id string) error {
	f, err := s.Repo.File(ctx, wid, id)
	if err != nil {
		return err
	}
	if f.Status != "ready" || !port.ValidLogicalKey(f.Key) {
		return ErrIntegrity
	}
	op, err := s.begin(ctx, 0, "delete")
	if err != nil {
		return err
	}
	defer s.Gate.FinishProjectOperation(context.WithoutCancel(ctx), op.ID)
	if err = op.Store.Delete(ctx, f.Key); err != nil && !errors.Is(err, port.ErrMissing) {
		return err
	}
	return s.Repo.Tombstone(ctx, wid, id)
}

// RunPending resumes committed uploads and deterministically cleans up their staging objects.
func (s *ProjectService) RunPending(ctx context.Context) error {
	work, err := s.Repo.Pending(ctx)
	if err != nil {
		return err
	}
	var first error
	for _, item := range work {
		err = s.Repo.WithUpload(ctx, item.ID, func() error {
			u, err := s.Repo.Upload(ctx, item.Workspace, item.User, item.ID)
			if err != nil {
				return err
			}
			if u.Operation == "" {
				return nil
			}
			if u.StagingCleaned {
				return s.finishCleaned(ctx, u)
			}
			op, err := s.Gate.ResumeProjectUpload(ctx, u.Operation)
			if err != nil {
				return err
			}
			if u.Status == "uploading" {
				if time.Now().Before(u.Expires) {
					return nil
				}
				if err = s.Repo.Transition(ctx, u.ID, "uploading", "cancelled", nil); err != nil {
					return err
				}
				u.Status = "cancelled"
			}
			if u.Status == "processing" {
				err = s.publish(ctx, u, op.Store)
				if err != nil {
					if !errors.Is(err, ErrIntegrity) && !errors.Is(err, port.ErrMissing) && !errors.Is(err, ErrWriterRevoked) {
						return err
					}
					if err = s.Repo.Transition(ctx, u.ID, "processing", "rejected", nil); err != nil {
						return err
					}
					u.Status = "rejected"
				} else {
					u.Status = "ready"
				}
			}
			if u.StagingSignedUntil != nil && time.Now().Before(*u.StagingSignedUntil) {
				return nil
			}
			if u.Status != "ready" {
				// A crash or revoked writer may have left a private, unpublished final object.
				if err = op.Store.Delete(ctx, u.FileKey()); err != nil && !errors.Is(err, port.ErrMissing) {
					return err
				}
			}
			if u.CloudUpload != "" && u.Status != "ready" {
				if err = op.Store.AbortMultipart(ctx, u.StagingKey(), u.CloudUpload); err != nil && !errors.Is(err, port.ErrMissing) {
					return err
				}
			}
			if err = op.Store.Delete(ctx, u.StagingKey()); err != nil && !errors.Is(err, port.ErrMissing) {
				return err
			}
			if err = s.Repo.MarkCleaned(ctx, u.ID); err != nil {
				return err
			}
			return s.finishCleaned(ctx, u)
		})
		if err != nil && !errors.Is(err, ErrConflict) && first == nil {
			first = err
		}
	}
	return first
}

func (s *ProjectService) publish(ctx context.Context, u Session, remote port.ProjectStore) error {
	if u.Mode == "multipart" {
		// A worker may have completed the provider upload before restarting.
		reader, err := remote.Open(ctx, u.StagingKey())
		if err == nil {
			reader.Close()
		} else if errors.Is(err, port.ErrMissing) {
			if err = remote.CompleteMultipart(ctx, u.StagingKey(), u.CloudUpload, u.Parts); err != nil {
				return err
			}
		} else {
			return err
		}
	}
	body, err := remote.Open(ctx, u.StagingKey())
	if err != nil {
		return err
	}
	defer body.Close()
	snapshot, err := os.CreateTemp("", "saasforge-upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(snapshot.Name())
	defer snapshot.Close()
	if err = verifyStream(body, u.Input.Size, u.Input.SHA256, snapshot); err != nil {
		return err
	}
	if err = verifyType(ctx, snapshot, u.Input.ContentType); err != nil {
		return err
	}
	if _, err = snapshot.Seek(0, io.SeekStart); err != nil {
		return err
	}
	err = remote.Create(ctx, u.FileKey(), snapshot, u.Input.Size, u.Input.ContentType)
	if errors.Is(err, port.ErrExists) {
		existing, openErr := remote.Open(ctx, u.FileKey())
		if openErr != nil {
			return openErr
		}
		defer existing.Close()
		err = verifyStream(existing, u.Input.Size, u.Input.SHA256, io.Discard)
	}
	if err != nil {
		return err
	}
	return s.Repo.Publish(ctx, u)
}

func (s *ProjectService) finishCleaned(ctx context.Context, u Session) error {
	if err := s.Gate.FinishProjectOperation(ctx, u.Operation); err != nil {
		return err
	}
	return s.Repo.ClearOperation(ctx, u.ID)
}
