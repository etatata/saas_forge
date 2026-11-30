package platformconfig

import (
	"errors"
	"time"
)

type StorageCutoverStatus struct {
	Phase             string        `json:"phase"`
	SourceRevision    int64         `json:"sourceRevision"`
	TargetRevision    int64         `json:"targetRevision"`
	PendingOperations int64         `json:"pendingOperations"`
	PendingUploads    int64         `json:"pendingUploads"`
	LastSignedExpiry  *time.Time    `json:"lastSignedExpiry,omitempty"`
	Probe             *StorageProbe `json:"probe,omitempty"`
}

type StorageProbe struct {
	Revision  int64     `json:"revision"`
	Status    string    `json:"status"`
	ExpiresAt time.Time `json:"expiresAt"`
}

var ErrStorageNotReady = errors.New("project storage is not ready")
var ErrStorageProbe = errors.New("candidate storage probe failed")
