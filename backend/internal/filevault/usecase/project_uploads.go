package usecase

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"

	"saasforge.local/backend/internal/filevault/port"
	"saasforge.local/backend/internal/kernel"
)

type ProjectService struct {
	AdmitDelete  func(context.Context, string, string) error
	ResumeDelete func(context.Context, string) (port.ProjectOperation, error)
	AdmitUpload  func(context.Context, Session) (Session, error)
	Repo         Repository
	Gate         port.ProjectGate
}

const grantLife = 5 * time.Minute

var hexDigest = regexp.MustCompile("^[0-9a-f]{64}$")
var allowedTypes = map[string]bool{"image/png": true, "image/jpeg": true, "video/mp4": true, "video/webm": true, "text/plain": true, "application/pdf": true, "application/octet-stream": true, "application/zip": true}

func validInput(i FileInput) bool {
	return i.Size > 0 && i.Size <= MaxFileSize && hexDigest.MatchString(i.SHA256) && allowedTypes[i.ContentType] && strings.TrimSpace(i.Name) != "" && len(i.Name) <= 255 && !strings.ContainsAny(i.Name, "/\\") && strings.IndexFunc(i.Name, unicode.IsControl) < 0
}
func (s *ProjectService) begin(ctx context.Context, rev int64, kind string) (port.ProjectOperation, error) {
	if s.Gate == nil {
		return port.ProjectOperation{}, ErrMaintenance
	}
	op, err := s.Gate.BeginProjectOperation(ctx, rev, kind)
	if err != nil {
		return op, errors.Join(ErrMaintenance, err)
	}
	return op, nil
}
func (s *ProjectService) signed(ctx context.Context, rev int64, sign func(port.ProjectStore) (port.SignedRequest, error)) (*Grant, error) {
	op, err := s.begin(ctx, rev, "sign")
	if err != nil {
		return nil, err
	}
	defer s.Gate.FinishProjectOperation(context.WithoutCancel(ctx), op.ID)
	signed, err := sign(op.Store)
	if err != nil {
		return nil, err
	}
	if err = s.Gate.RegisterProjectSignature(ctx, op.ID, signed.ExpiresAt); err != nil {
		return nil, ErrMaintenance
	}
	headers := signed.Headers
	if headers == nil {
		headers = map[string]string{}
	}
	return &Grant{URL: signed.URL, Headers: headers, ExpiresAt: signed.ExpiresAt}, nil
}
func (s *ProjectService) Create(ctx context.Context, wid, uid, key string, input FileInput) (Upload, error) {
	if !validInput(input) || strings.TrimSpace(key) == "" || len(key) > 128 {
		return Upload{}, ErrInput
	}
	prior, err := s.Repo.ByRequest(ctx, wid, uid, key)
	if errors.Is(err, ErrNotFound) {
		mode := "single"
		if input.Size > SingleLimit {
			mode = "multipart"
		}
		request := Session{Upload: Upload{ID: kernel.NewID(), FileID: kernel.NewID(), Mode: mode}, Workspace: wid, User: uid, RequestKey: key, Input: input, Expires: time.Now().Add(24 * time.Hour)}
		if s.AdmitUpload == nil {
			return Upload{}, ErrMaintenance
		}
		prior, err = s.AdmitUpload(ctx, request)
	}
	if err != nil {
		return Upload{}, err
	}
	if prior.Input != input {
		return Upload{}, ErrConflict
	}
	return s.Status(ctx, wid, uid, prior.ID)
}
func (s *ProjectService) Status(ctx context.Context, wid, uid, id string) (Upload, error) {
	session, err := s.Repo.Upload(ctx, wid, uid, id)
	if err != nil {
		return Upload{}, err
	}
	if session.Status != "uploading" {
		return session.Upload, nil
	}
	if !time.Now().Before(session.Expires) {
		return Upload{}, ErrConflict
	}
	if session.Mode == "single" {
		session.Grant, err = s.signed(ctx, session.Revision, func(remote port.ProjectStore) (port.SignedRequest, error) {
			request, err := remote.SignPut(ctx, session.StagingKey(), session.Input.ContentType, session.Input.Size, grantLife)
			if err == nil {
				err = s.Repo.RecordStagingSignature(ctx, session.ID, request.ExpiresAt)
			}
			return request, err
		})
	}
	return session.Upload, err
}
func (s *ProjectService) Part(ctx context.Context, wid, uid, id string, n int32) (*Grant, error) {
	var grant *Grant
	err := s.Repo.WithUpload(ctx, id, func() error {
		u, err := s.Repo.Upload(ctx, wid, uid, id)
		if err != nil {
			return err
		}
		count := (u.Input.Size + PartSize - 1) / PartSize
		if u.Status != "uploading" || u.Mode != "multipart" || n < 1 || int64(n) > count || !time.Now().Before(u.Expires) {
			return ErrConflict
		}
		grant, err = s.signed(ctx, u.Revision, func(remote port.ProjectStore) (port.SignedRequest, error) {
			if u.CloudUpload == "" {
				cloud, err := remote.BeginMultipart(ctx, u.StagingKey(), u.Input.ContentType)
				if err != nil {
					return port.SignedRequest{}, err
				}
				if err = s.Repo.SetCloudUpload(ctx, id, cloud); err != nil {
					_ = remote.AbortMultipart(context.WithoutCancel(ctx), u.StagingKey(), cloud)
					return port.SignedRequest{}, err
				}
				u.CloudUpload = cloud
			}
			size := min(PartSize, u.Input.Size-(int64(n)-1)*PartSize)
			return remote.SignPart(ctx, u.StagingKey(), u.CloudUpload, n, size, grantLife)
		})
		return err
	})
	return grant, err
}
func (s *ProjectService) Complete(ctx context.Context, wid, uid, id string, parts []port.CompletedPart) (Upload, error) {
	u, err := s.Repo.Upload(ctx, wid, uid, id)
	if err != nil {
		return Upload{}, err
	}
	if u.Status == "processing" || u.Status == "ready" {
		return u.Upload, nil
	}
	if u.Status != "uploading" || !time.Now().Before(u.Expires) {
		return Upload{}, ErrConflict
	}
	if u.Mode == "multipart" {
		if u.CloudUpload == "" || int64(len(parts)) != (u.Input.Size+PartSize-1)/PartSize {
			return Upload{}, ErrInput
		}
		for i, part := range parts {
			if part.Number != int32(i+1) || part.ETag == "" || len(part.ETag) > 256 {
				return Upload{}, ErrInput
			}
		}
	} else if len(parts) != 0 {
		return Upload{}, ErrInput
	}
	if err = s.Repo.Transition(ctx, id, "uploading", "processing", parts); err != nil {
		if errors.Is(err, ErrConflict) {
			return s.Status(ctx, wid, uid, id)
		}
		return Upload{}, err
	}
	u.Status = "processing"
	return u.Upload, nil
}
func (s *ProjectService) Cancel(ctx context.Context, wid, uid, id string) error {
	return s.Repo.WithUpload(ctx, id, func() error {
		u, err := s.Repo.Upload(ctx, wid, uid, id)
		if err != nil {
			return err
		}
		if u.Status == "cancelled" {
			return nil
		}
		if u.Status != "uploading" && u.Status != "processing" {
			return ErrConflict
		}
		return s.Repo.Transition(ctx, id, u.Status, "cancelled", nil)
	})
}
func (s *ProjectService) List(ctx context.Context, wid string) ([]File, error) {
	return s.Repo.Files(ctx, wid)
}
