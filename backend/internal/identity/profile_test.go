package identity

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
)

func TestPersonalProfilePersistsOnlySelfAndRejectsStaleOrUnreleasedPreferences(t *testing.T) {
	s, _ := fixture(t)
	owner := merchantSession(t, s)
	ctx := context.Background()
	p, err := s.GetProfile(ctx, owner)
	if err != nil || p.UserID != owner.UserID || p.Revision != "0" || p.UILocale != "zh-CN" {
		t.Fatal("initial personal profile unavailable", p, err)
	}
	next, err := s.UpdateProfile(ctx, owner, ProfileInput{Nickname: "  测试商家  ", UILocale: "zh-CN", ExpectedRevision: p.Revision})
	if err != nil || next.Nickname != "测试商家" || next.Revision == p.Revision {
		t.Fatal("profile update lost normalized nickname", next, err)
	}
	if _, err = s.UpdateProfile(ctx, owner, ProfileInput{Nickname: "stale", UILocale: "zh-CN", ExpectedRevision: p.Revision}); !errors.Is(err, ErrConflict) {
		t.Fatal("stale profile overwrote current nickname", err)
	}
	for _, input := range []ProfileInput{{Nickname: "English", UILocale: "en", ExpectedRevision: next.Revision}, {Nickname: strings.Repeat("字", 81), UILocale: "zh-CN", ExpectedRevision: next.Revision}, {Nickname: "bad\nname", UILocale: "zh-CN", ExpectedRevision: next.Revision}} {
		if _, err = s.UpdateProfile(ctx, owner, input); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid or unreleased preference accepted", err)
		}
	}
	other := teamActor(t, s, "profile-other@example.test")
	unchanged, err := s.GetProfile(ctx, other)
	if err != nil || unchanged.Nickname != "" {
		t.Fatal("profile changed another account", err)
	}
	again, _, err := s.Login(ctx, Merchant, owner.Email, fixturePassword, "", "profile-relogin")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProfile(ctx, again)
	if err != nil || got.Nickname != "测试商家" || got.UILocale != "zh-CN" {
		t.Fatal("preferences lost on relogin", got, err)
	}
	if _, err = s.GetProfile(ctx, Session{IdentityDomain: Admin, UserID: owner.UserID}); !errors.Is(err, ErrForbidden) {
		t.Fatal("admin identity used merchant profile", err)
	}
}
func avatarPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 400; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 40, B: 30, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestAvatarIsValidatedNormalizedAndPrivateToCurrentAccount(t *testing.T) {
	s, _ := fixture(t)
	owner := merchantSession(t, s)
	ctx := context.Background()
	raw := avatarPNG(t)
	if _, err := s.UploadAvatar(ctx, owner, "0", bytes.NewReader(raw)); !errors.Is(err, ErrAvatarUnavailable) {
		t.Fatal("unconfigured storage reported upload success", err)
	}
	store, err := NewLocalAvatarStore(filepath.Join(t.TempDir(), "avatars"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.AvatarStore = store
	p, err := s.UploadAvatar(ctx, owner, "0", bytes.NewReader(append(raw, []byte("discard-this-metadata")...)))
	if err != nil || p.AvatarVersion == nil || p.Revision == "0" {
		t.Fatal("valid avatar not installed", p, err)
	}
	data, err := s.ReadAvatar(ctx, owner, *p.AvatarVersion)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 || bytes.Contains(data, []byte("discard-this-metadata")) {
		t.Fatal("avatar was not normalized", err)
	}
	other := teamActor(t, s, "avatar-other@example.test")
	if _, err = s.ReadAvatar(ctx, other, *p.AvatarVersion); !errors.Is(err, ErrNotFound) {
		t.Fatal("avatar leaked to another account", err)
	}
	if _, err = s.UploadAvatar(ctx, owner, "0", bytes.NewReader(raw)); !errors.Is(err, ErrConflict) {
		t.Fatal("stale avatar upload overwrote profile", err)
	}
	for _, bad := range [][]byte{[]byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>"), raw[:20], bytes.Repeat([]byte("a"), 5*1024*1024+1)} {
		if _, err = s.UploadAvatar(ctx, owner, p.Revision, bytes.NewReader(bad)); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid image accepted", err)
		}
	}
}
func TestProfileAuditFailureRollsBackDataAndAvatarPointer(t *testing.T) {
	s, _ := fixture(t)
	owner := merchantSession(t, s)
	ctx := context.Background()
	store, err := NewLocalAvatarStore(filepath.Join(t.TempDir(), "avatars"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.AvatarStore = store
	if _, err = fixtureDB(t, s).Exec("ALTER TABLE identity_audit ADD CONSTRAINT fixture_profile_audit_failure CHECK (action NOT IN ('profile_updated','avatar_updated'))"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateProfile(ctx, owner, ProfileInput{Nickname: "rollback", UILocale: "zh-CN", ExpectedRevision: "0"}); err == nil {
		t.Fatal("profile ignored audit failure")
	}
	if _, err = s.UploadAvatar(ctx, owner, "0", bytes.NewReader(avatarPNG(t))); err == nil {
		t.Fatal("avatar ignored audit failure")
	}
	p, err := s.GetProfile(ctx, owner)
	if err != nil || p.Nickname != "" || p.Revision != "0" || p.AvatarVersion != nil {
		t.Fatal("audit failure left partial profile", p, err)
	}
}
