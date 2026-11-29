package filevault

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"saasforge.local/backend/internal/kernel"
	"strings"
	"testing"
	"time"
)

type uploadMemory struct {
	record          Record
	creation        UploadCreation
	result          VersionResult
	replicas        []ReplicaRecord
	audits          []string
	auditErr        error
	unrestrictedErr error
	inside          bool
}

func (m *uploadMemory) LockUpload(_ context.Context, user, wid, id string) (Record, error) {
	if m.record.ID != id || m.record.WorkspaceID != wid || user != "" && user != m.creation.UserID {
		return Record{}, kernel.ErrNotFound
	}
	return m.record, nil
}
func (m *uploadMemory) FindUpload(_ context.Context, wid, user, key string) (string, string, bool, error) {
	if m.record.ID != "" && m.creation.WorkspaceID == wid && m.creation.UserID == user && m.creation.Key == key {
		return m.record.ID, m.creation.Fingerprint, true, nil
	}
	return "", "", false, nil
}
func (m *uploadMemory) RequireUnrestricted(context.Context, string) error { return m.unrestrictedErr }
func (m *uploadMemory) InsertUpload(_ context.Context, in UploadCreation) error {
	m.creation = in
	m.record = Record{Upload: Upload{ID: in.ID, WorkspaceID: in.WorkspaceID, FileID: in.FileID, VersionID: in.VersionID, Name: in.Input.Name, State: "awaiting_upload", ExpiresAt: in.ExpiresAt}, ExpectedSHA: in.Input.SHA256, ExpectedSize: in.Input.ByteSize, ContentType: in.Input.ContentType}
	return nil
}
func (m *uploadMemory) ReceiveUpload(_ context.Context, id, key string) error {
	m.record.StagingKey = key
	m.record.State = "uploaded"
	m.record.FailureCode = nil
	return nil
}
func (m *uploadMemory) ResetVersion(context.Context, string) error {
	m.result = VersionResult{State: "pending"}
	return nil
}
func (m *uploadMemory) StartValidation(_ context.Context, id, version, token string, until time.Time) error {
	m.record.Token = token
	m.record.LeaseUntil = &until
	m.record.State = "validating"
	return nil
}
func (m *uploadMemory) SaveVersion(_ context.Context, id string, result VersionResult) error {
	m.result = result
	m.record.SHA256 = result.SHA256
	m.record.ByteSize = result.ByteSize
	m.record.Media = result.Media
	return nil
}
func (m *uploadMemory) SaveReplica(_ context.Context, record ReplicaRecord) error {
	m.replicas = append(m.replicas, record)
	return nil
}
func (m *uploadMemory) FinishValidation(_ context.Context, id, state string, failure *string) error {
	m.record.State = state
	m.record.Token = ""
	m.record.LeaseUntil = nil
	m.record.FailureCode = failure
	return nil
}
func (m *uploadMemory) Audit(_ context.Context, _ kernel.Actor, wid, id, action string) error {
	if m.auditErr != nil {
		return m.auditErr
	}
	m.audits = append(m.audits, action)
	return nil
}
func (m *uploadMemory) within(_ context.Context, _ kernel.Actor, _ string, fn func(UploadStore) error) error {
	before := *m
	before.replicas = append([]ReplicaRecord{}, m.replicas...)
	before.audits = append([]string{}, m.audits...)
	m.inside = true
	err := fn(m)
	m.inside = false
	if err != nil {
		*m = before
	}
	return err
}

type uploadPortValidator struct{ run func() (Media, error) }

func (v uploadPortValidator) Validate(context.Context, string, string) (Media, error) { return v.run() }

func TestCreateRejectsRetiredMediaContentType(t *testing.T) {
	service := &Service{}
	_, err := service.Create(context.Background(), kernel.Actor{Domain: kernel.User, UserID: "actor"}, "workspace", Input{
		Name: "fixture." + "mp4", ContentType: "v" + "ideo/mp4", ByteSize: 1, SHA256: strings.Repeat("a", 64), RightsBasis: "synthetic",
	}, "key")
	if !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("retired media upload was accepted: %v", err)
	}
}

func TestUploadLifecycleUsesSemanticPortsAndFreezesOneVersion(t *testing.T) {
	for _, mode := range []string{"success", "invalid-media", "unavailable", "publication-audit-failure", "lease-expired-during-io"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			memory := &uploadMemory{}
			clock := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
			store, err := NewLocalStore(filepath.Join(t.TempDir(), "private"))
			if err != nil {
				t.Fatal(err)
			}
			auditFailure := errors.New("audit unavailable")
			validator := uploadPortValidator{run: func() (Media, error) {
				if memory.inside {
					t.Fatal("media I/O held transaction")
				}
				switch mode {
				case "invalid-media":
					return Media{}, ErrMediaInvalid
				case "unavailable":
					return Media{}, ErrUnavailable
				case "publication-audit-failure":
					memory.auditErr = auditFailure
				case "lease-expired-during-io":
					clock = clock.Add(61 * time.Second)
				}
				return Media{Kind: "image", ContentType: "image/png", Width: 8, Height: 8, Streams: 1}, nil
			}}
			service := New(store, validator, func() time.Time { return clock }, nil, Hooks{Within: memory.within})
			actor := kernel.Actor{Domain: kernel.User, UserID: "actor"}
			raw := []byte("synthetic-byte-fixture")
			hash := sha256.Sum256(raw)
			input := Input{Name: "fixture.png", ContentType: "image/png", ByteSize: int64(len(raw)), SHA256: hex.EncodeToString(hash[:]), RightsBasis: "synthetic"}
			created, err := service.Create(ctx, actor, "workspace", input, "key")
			if err != nil {
				t.Fatal(err)
			}
			if replay, err := service.Create(ctx, actor, "workspace", input, "key"); err != nil || replay.ID != created.ID || len(memory.audits) != 1 {
				t.Fatalf("creation replay: %+v %v", replay, err)
			}
			changed := input
			changed.Name = "other.png"
			if _, err := service.Create(ctx, actor, "workspace", changed, "key"); !errors.Is(err, kernel.ErrConflict) {
				t.Fatalf("payload drift accepted: %v", err)
			}
			if _, err := service.Put(ctx, actor, "workspace", created.ID, bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
			got, err := service.Complete(ctx, actor, "workspace", created.ID)
			switch mode {
			case "success":
				if err != nil || got.State != "ready" || len(memory.replicas) != 1 || memory.result.SHA256 == nil || *memory.result.SHA256 != input.SHA256 || memory.result.ByteSize == nil || *memory.result.ByteSize != input.ByteSize {
					t.Fatalf("publication facts: %+v %v", got, err)
				}
				if replay, err := service.Complete(ctx, actor, "workspace", created.ID); err != nil || replay.VersionID != created.VersionID || len(memory.replicas) != 1 || len(memory.audits) != 3 {
					t.Fatalf("completion replay: %+v %v", replay, err)
				}
			case "invalid-media":
				if err != nil || got.State != "rejected" || memory.result.State != "rejected" || len(memory.replicas) != 0 || got.FailureCode == nil || *got.FailureCode != "MEDIA_INVALID" {
					t.Fatalf("media rejection: %+v %v", got, err)
				}
			case "unavailable":
				if !errors.Is(err, ErrUnavailable) || got.State != "uploaded" || memory.result.State != "pending" || len(memory.replicas) != 0 {
					t.Fatalf("infrastructure failure: %+v %v", got, err)
				}
			case "publication-audit-failure":
				if !errors.Is(err, auditFailure) || memory.record.State != "validating" || len(memory.replicas) != 0 || len(memory.audits) != 2 {
					t.Fatalf("audit rollback: %+v %v", memory, err)
				}
			case "lease-expired-during-io":
				if !errors.Is(err, kernel.ErrConflict) || memory.record.State != "validating" || len(memory.replicas) != 0 {
					t.Fatalf("lease fence: %+v %v", memory, err)
				}
			}
		})
	}
}
