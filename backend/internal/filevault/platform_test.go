package filevault

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"saasforge.local/backend/internal/kernel"
)

type resultValidator struct {
	media Media
	err   error
}

type platformMemory struct {
	record PlatformFileRecord
	err    error
}

func (m *platformMemory) InsertPlatformFile(_ context.Context, record PlatformFileRecord) error {
	m.record = record
	return m.err
}

func TestPlatformRegistrationUsesValidatedFactsAndSemanticStore(t *testing.T) {
	bytesStore, err := NewLocalStore(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("validated platform fixture")
	media := Media{Kind: "image", ContentType: "image/png", Width: 24, Height: 16, Streams: 1}
	file, err := ValidatePlatform(context.Background(), bytesStore, resultValidator{media: media}, bytes.NewReader(raw), "image/png", "image")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 11, 8, 30, 0, 0, time.UTC)
	store := &platformMemory{}
	id, err := RegisterPlatform(context.Background(), store, file, at)
	hash := sha256.Sum256(raw)
	if err != nil || id == "" || store.record.ID != id || store.record.StorageKey == "" || store.record.SHA256 != hex.EncodeToString(hash[:]) || store.record.ByteSize != int64(len(raw)) || store.record.ContentType != "image/png" || store.record.Media != media || store.record.Provider != "local-development" || store.record.PolicyVersion != "dev-media-v1" || !store.record.CreatedAt.Equal(at) {
		t.Fatalf("platform registration facts: %+v %v", store.record, err)
	}
	if _, err := RegisterPlatform(context.Background(), nil, file, at); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing persistence port accepted: %v", err)
	}
	store.err = errors.New("registration unavailable")
	if _, err := RegisterPlatform(context.Background(), store, file, at); !errors.Is(err, store.err) {
		t.Fatalf("registration failure lost: %v", err)
	}
}

func (v resultValidator) Validate(context.Context, string, string) (Media, error) {
	return v.media, v.err
}

func TestRejectedPlatformValidationCannotBeRegistered(t *testing.T) {
	for _, tc := range []struct {
		name      string
		validator resultValidator
	}{
		{"decoder rejection", resultValidator{err: ErrMediaInvalid}},
		{"wrong media kind", resultValidator{media: Media{Kind: "audio", ContentType: "audio/wav"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := NewLocalStore(filepath.Join(t.TempDir(), "files"))
			if err != nil {
				t.Fatal(err)
			}
			file, err := ValidatePlatform(context.Background(), store, tc.validator, bytes.NewBufferString("rejected fixture"), "image/png", "image")
			if !errors.Is(err, ErrMediaInvalid) {
				t.Fatalf("expected rejection, got %v", err)
			}
			defer func() {
				if recover() != nil {
					t.Error("rejected platform file reached database registration")
				}
			}()
			// A rejected result must fail before accessing the transaction.
			if _, err := RegisterPlatform(context.Background(), nil, file, time.Now()); !errors.Is(err, kernel.ErrInvalid) {
				t.Fatalf("rejected platform file accepted: %v", err)
			}
		})
	}
}

func TestActorCannotAuthorizeVaultWithoutSessionHook(t *testing.T) {
	store, err := NewLocalStore(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	s := New(store, resultValidator{}, nil, nil, Hooks{})
	if _, err := s.Get(context.Background(), kernel.Actor{Domain: "merchant", UserID: kernel.NewID()}, kernel.NewID(), kernel.NewID()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("actor unexpectedly authorized access: %v", err)
	}
}
