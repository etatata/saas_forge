package filevault

import (
	"context"
	"saasforge.local/backend/internal/kernel"
	"errors"
	"testing"
)

type retryMemory struct {
	upload  Upload
	err     error
	reset   bool
	audited bool
	owner   string
}

func (m *retryMemory) LockRetryUpload(context.Context, string, string) (Upload, error) {
	return m.upload, nil
}
func (m *retryMemory) ResetRejectedUpload(_ context.Context, wid, id, version string) error {
	if wid != "workspace" || id != "upload" || version != "version" {
		return kernel.ErrInvalid
	}
	m.reset = true
	m.upload.State = "uploaded"
	return nil
}
func (m *retryMemory) AuditRetry(context.Context, kernel.Actor, string, string) error {
	m.audited = true
	return m.err
}
func (m *retryMemory) ReadOwnedRetryUpload(_ context.Context, owner, wid, id string) (Upload, error) {
	m.owner = owner
	return m.upload, nil
}

func TestRetryRejectedUsesSemanticPort(t *testing.T) {
	for _, state := range []string{"rejected", "ready", "uploaded", "validating"} {
		t.Run(state, func(t *testing.T) {
			memory := &retryMemory{upload: Upload{ID: "upload", VersionID: "version", State: state}}
			service := New(testObjectStore{}, resultValidator{}, nil, nil, Hooks{Within: func(context.Context, kernel.Actor, string, func(UploadStore) error) error { return nil }, RetryWithin: func(_ context.Context, actor kernel.Actor, wid string, fn func(RetryStore) error) error {
				return fn(memory)
			}})
			got, err := service.RetryRejected(context.Background(), kernel.Actor{UserID: "actor"}, "workspace", "upload")
			if state != "rejected" {
				if !errors.Is(err, kernel.ErrConflict) || memory.reset || memory.audited {
					t.Fatalf("non-rejected upload mutated: %+v %v", memory, err)
				}
				return
			}
			if err != nil || got.State != "uploaded" || !memory.reset || !memory.audited || memory.owner != "actor" {
				t.Fatalf("retry facts: %+v %v", memory, err)
			}
		})
	}
}
