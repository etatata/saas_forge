package assets

import (
	"bytes"
	"context"
	"dianying.local/backend/internal/identity"
	"errors"
	"os"
	"testing"
	"time"
)

type pathHookStore struct {
	ObjectStore
	beforeRead func(string) error
}

func (s pathHookStore) Path(key string) (string, error) {
	path, err := s.ObjectStore.Path(key)
	if err != nil {
		return "", err
	}
	if err := s.beforeRead(path); err != nil {
		return "", err
	}
	return path, nil
}

func TestPreviewReadRechecksAuthorizationAndRejectsCorruptBytes(t *testing.T) {
	for _, source := range []string{"local", "platform"} {
		for _, mode := range []string{"logout", "same-length-corruption", "short-content", "preview-revoked"} {
			if source == "local" && mode == "preview-revoked" {
				continue
			}
			t.Run(source+"/"+mode, func(t *testing.T) {
				t.Setenv("SYSTEM_ASSETS_ENABLED", "true")
				f := fixture(t)
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				var read func() ([]byte, string, error)
				var revokePreview func() error
				if source == "local" {
					upload, raw := f.create(t)
					if _, err := f.s.Put(ctx, f.session, f.wid, upload.ID, bytes.NewReader(raw)); err != nil {
						t.Fatal(err)
					}
					if _, err := f.s.Complete(ctx, f.session, f.wid, upload.ID); err != nil {
						t.Fatal(err)
					}
					read = func() ([]byte, string, error) { return f.s.Preview(ctx, f.session, f.wid, upload.ID, upload.VersionID) }
				} else {
					library := systemLibrary(f)
					asset := importSystem(t, library, "读取边界", "music", everyScope)
					read = func() ([]byte, string, error) { return f.s.SystemAssetPreview(ctx, f.session, f.wid, asset.ID) }
					revokePreview = func() error {
						_, err := library.UpdateScope(ctx, asset.ID, SystemAssetScope{Browsable: true})
						return err
					}
				}
				if raw, _, err := read(); err != nil || len(raw) == 0 {
					t.Fatalf("initial preview: %d %v", len(raw), err)
				}
				invoked := false
				f.s.store = pathHookStore{ObjectStore: f.s.store, beforeRead: func(path string) error {
					invoked = true
					switch mode {
					case "logout":
						return f.auth.Logout(ctx, identity.Merchant, f.raw)
					case "preview-revoked":
						return revokePreview()
					default:
						raw, err := os.ReadFile(path)
						if err != nil {
							return err
						}
						if mode == "short-content" {
							raw = raw[:len(raw)-1]
						} else {
							raw[0] ^= 255
						}
						return os.WriteFile(path, raw, 0600)
					}
				}}
				raw, mime, err := read()
				want := ErrUnavailable
				if mode == "logout" {
					want = identity.ErrUnauthenticated
				}
				if mode == "preview-revoked" {
					want = ErrSystemAssetNotPreviewable
				}
				if !invoked || !errors.Is(err, want) || len(raw) != 0 || mime != "" {
					t.Fatalf("restricted read returned bytes: invoked=%v bytes=%d mime=%q error=%v", invoked, len(raw), mime, err)
				}
			})
		}
	}
}
