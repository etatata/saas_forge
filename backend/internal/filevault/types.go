package filevault

import (
	"context"
	"dianying.local/backend/internal/filevault/storage"
	"errors"
	"io"
	"time"
)

var ErrUnavailable = errors.New("local asset validation unavailable")
var ErrMediaInvalid = errors.New("media validation rejected")
var ErrInvalidProvider = errors.New("unsupported asset storage provider")

const MaxBytes int64 = 32 * 1024 * 1024

type Input struct {
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	ByteSize    int64  `json:"byteSize"`
	SHA256      string `json:"sha256"`
	RightsBasis string `json:"rightsBasis"`
}
type Media struct {
	Kind            string  `json:"kind"`
	ContentType     string  `json:"contentType"`
	Width           int     `json:"width,omitempty"`
	Height          int     `json:"height,omitempty"`
	DurationSeconds float64 `json:"durationSeconds,omitempty"`
	Streams         int     `json:"streams"`
}

// Upload preserves the existing transport projection during extraction.
// Organization fields are filled by assets; readiness never grants a business
// purpose or license, and UsableForGeneration remains false here.
type Upload struct {
	Name                 string    `json:"name"`
	OrganizationRevision string    `json:"organizationRevision"`
	FolderID             *string   `json:"folderId"`
	ID                   string    `json:"id"`
	WorkspaceID          string    `json:"workspaceId"`
	FileID               string    `json:"fileId"`
	VersionID            string    `json:"versionId"`
	State                string    `json:"state"`
	ExpiresAt            time.Time `json:"expiresAt"`
	SHA256               *string   `json:"sha256"`
	ByteSize             *int64    `json:"byteSize"`
	Media                *Media    `json:"media"`
	FailureCode          *string   `json:"failureCode"`
	UsableForGeneration  bool      `json:"usableForGeneration"`
	Tags                 []string  `json:"tags,omitempty"`
	Purposes             []string  `json:"purposes,omitempty"`
}

type Validator interface {
	Validate(context.Context, string, string) (Media, error)
}

// ObjectStore is the provider-neutral byte contract. OSS and R2 adapters are
// injected independently; M1 only wires the local-development implementation.
type ObjectStore interface {
	Provider() string
	Write(string, io.Reader) (string, int64, error)
	Snapshot(string, string) (string, int64, error)
	Path(string) (string, error)
}

type finalPublisher interface {
	Publish(context.Context, string, string, int64, storage.WriteGuard) (storage.Location, error)
}
