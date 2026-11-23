package filevault

import (
	"context"
	"dianying.local/backend/internal/filevault/storage"
	"dianying.local/backend/internal/kernel"
	"time"
)

type UploadCreation struct {
	ID, WorkspaceID, UserID, FileID, VersionID, Key, Fingerprint string
	Input                                                        Input
	CreatedAt, ExpiresAt                                         time.Time
}

type VersionResult struct {
	State    string
	SHA256   *string
	ByteSize *int64
	Media    *Media
}

type ReplicaRecord struct {
	ID, WorkspaceID, VersionID, SHA256 string
	ByteSize                           int64
	Location                           storage.Location
	CreatedAt                          time.Time
}

type UploadStore interface {
	LockUpload(context.Context, string, string, string) (Record, error)
	FindUpload(context.Context, string, string, string) (string, string, bool, error)
	RequireUnrestricted(context.Context, string) error
	InsertUpload(context.Context, UploadCreation) error
	ReceiveUpload(context.Context, string, string) error
	ResetVersion(context.Context, string) error
	StartValidation(context.Context, string, string, string, time.Time) error
	SaveVersion(context.Context, string, VersionResult) error
	SaveReplica(context.Context, ReplicaRecord) error
	FinishValidation(context.Context, string, string, *string) error
	Audit(context.Context, kernel.Actor, string, string, string) error
}
