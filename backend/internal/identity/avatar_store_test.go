package identity

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDevelopmentAvatarConfigRejectsPublicOriginsAndImplicitEnablement(t *testing.T) {
	t.Setenv("IDENTITY_KEY_HEX", hex.EncodeToString([]byte(strings.Repeat("K", 32))))
	t.Setenv("MERCHANT_ORIGIN", "https://merchant.test")
	t.Setenv("ADMIN_ORIGIN", "https://admin.test")
	t.Setenv("SMTP_ADDR", "")
	t.Setenv("DEV_AVATAR_DIR", filepath.Join(t.TempDir(), "private"))
	t.Setenv("PROFILE_DEV_MODE", "")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("directory implicitly enabled developer storage")
	}
	t.Setenv("PROFILE_DEV_MODE", "true")
	if _, err := ConfigFromEnv(); err == nil {
		t.Fatal("developer storage accepted public merchant origin")
	}
	t.Setenv("MERCHANT_ORIGIN", "http://localhost:4300")
	cfg, err := ConfigFromEnv()
	if err != nil || cfg.AvatarStore == nil {
		t.Fatal("explicit localhost developer storage unavailable", err)
	}
}
func TestLocalAvatarStoreRejectsTraversalOverwriteAndSymlinkEscape(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "avatars")
	store, err := NewLocalAvatarStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := "00000000-0000-0000-0000-000000000001.png"
	if err = store.Put("../escape", []byte("wrong")); err == nil {
		t.Fatal("path traversal accepted")
	}
	if err = store.Put(key, []byte("original")); err != nil {
		t.Fatal(err)
	}
	if err = store.Put(key, []byte("replacement")); err == nil {
		t.Fatal("immutable avatar version overwritten")
	}
	got, err := store.Get(key)
	if err != nil || !bytes.Equal(got, []byte("original")) {
		t.Fatal("stored version changed", err)
	}
	outside := filepath.Join(t.TempDir(), "private")
	if err = os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	link := "00000000-0000-0000-0000-000000000002.png"
	if err = os.Symlink(outside, filepath.Join(dir, link)); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Get(link); err == nil {
		t.Fatal("avatar root allowed symlink escape")
	}
}
