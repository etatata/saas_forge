package usecase

import (
	"context"
	"errors"
	"time"

	"saasforge.local/backend/internal/filevault/port"
)

var (
	ErrInput         = errors.New("invalid file request")
	ErrNotFound      = errors.New("file or upload not found")
	ErrWriterRevoked = errors.New("upload writer no longer authorized")
	ErrConflict      = errors.New("file state conflict")
	ErrIntegrity     = errors.New("file integrity check failed")
	ErrMaintenance   = errors.New("project storage unavailable for new operations")
)

const (
	SingleLimit int64 = 32 << 20
	PartSize    int64 = 8 << 20
	MaxFileSize int64 = 8 << 30
)

type FileInput struct {
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
}
type File struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	Status      string `json:"status"`
	Key, SHA256 string `json:"-"`
}
type Grant struct {
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expiresAt"`
}
type Upload struct {
	ID       string `json:"id"`
	FileID   string `json:"fileId"`
	Mode     string `json:"mode"`
	Status   string `json:"status"`
	PartSize int64  `json:"partSize,omitempty"`
	Grant    *Grant `json:"grant,omitempty"`
}
type Session struct {
	Upload
	Workspace, User, RequestKey, Operation, CloudUpload string
	Input                                               FileInput
	Revision                                            int64
	Expires                                             time.Time
	StagingSignedUntil                                  *time.Time
	StagingCleaned                                      bool
	Parts                                               []port.CompletedPart
}

func (s Session) StagingKey() string { return "staging/" + s.Workspace + "/" + s.ID }
func (s Session) FileKey() string    { return "workspaces/" + s.Workspace + "/files/" + s.FileID + "/v1" }

type Repository interface {
	Files(context.Context, string) ([]File, error)
	File(context.Context, string, string) (File, error)
	DeleteReceipt(context.Context, string, string) (DeleteReceipt, error)
	PendingDeletes(context.Context) ([]DeleteReceipt, error)
	ConfirmSourceDelete(context.Context, string) error
	ClearDelete(context.Context, string) error
	Save(context.Context, Session) (Session, error)
	ByRequest(context.Context, string, string, string) (Session, error)
	Upload(context.Context, string, string, string) (Session, error)
	SetCloudUpload(context.Context, string, string) error
	Transition(context.Context, string, string, string, []port.CompletedPart) error
	Publish(context.Context, Session) error
	RecordStagingSignature(context.Context, string, time.Time) error
	MarkCleaned(context.Context, string) error
	ClearOperation(context.Context, string) error
	Pending(context.Context) ([]Session, error)
	WithUpload(context.Context, string, func() error) error
}
