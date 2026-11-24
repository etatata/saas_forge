package filevault

import (
	"errors"
	"time"
)

type UploadIntent struct {
	ID, WorkspaceID, ObjectKey, ContentType string
	Size, CompletedSize                     int64
	ExpiresAt                               time.Time
	Completed                               bool
}

func NewUploadIntent(id, workspaceID, objectKey, contentType string, size int64, now time.Time, lifetime time.Duration) (UploadIntent, error) {
	if id == "" || workspaceID == "" || objectKey == "" || size <= 0 {
		return UploadIntent{}, errors.New("upload intent fields are required")
	}
	if !OwnsWorkspaceKey(workspaceID, objectKey) {
		return UploadIntent{}, ErrUnauthorizedObject
	}
	return UploadIntent{ID: id, WorkspaceID: workspaceID, ObjectKey: objectKey, ContentType: contentType, Size: size, ExpiresAt: now.Add(lifetime)}, nil
}

func (i *UploadIntent) Complete(now time.Time, size int64, contentType string) error {
	if i.Completed {
		return nil
	}
	if !now.Before(i.ExpiresAt) {
		return errors.New("upload intent expired")
	}
	if size != i.Size || contentType != i.ContentType {
		return errors.New("upload metadata mismatch")
	}
	i.Completed, i.CompletedSize = true, size
	return nil
}
