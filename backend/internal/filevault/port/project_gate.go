package port

import (
	"context"
	"time"
)

// ProjectOperation binds a single accepted operation to the authoritative
// configuration revision and its private object store.
type ProjectOperation struct {
	ID       string
	Revision int64
	Store    ProjectStore
}

type ProjectGate interface {
	BeginProjectOperation(ctx context.Context, expectedRevision int64, kind string) (ProjectOperation, error)
	RegisterProjectSignature(ctx context.Context, operationID string, expiresAt time.Time) error
	FinishProjectOperation(ctx context.Context, operationID string) error
	ResumeProjectUpload(ctx context.Context, operationID string) (ProjectOperation, error)
}
