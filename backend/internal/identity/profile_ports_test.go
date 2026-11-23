package identity

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

// A revoked session after waiting for the account lock must never write profile data.
func TestProfilePortRechecksSessionAfterLock(t *testing.T) {
	p := &memoryProfile{profile: Profile{UserID: "u", Revision: "0", UILocale: "zh-CN"}, revokedOnLock: true}
	s := profilePortService(p)
	_, err := s.UpdateProfile(context.Background(), Session{IdentityDomain: Merchant, UserID: "u"}, ProfileInput{Nickname: "changed", UILocale: "zh-CN", ExpectedRevision: "0"})
	if !errors.Is(err, ErrUnauthenticated) || p.profile.Nickname != "" {
		t.Fatalf("revoked session wrote profile: %v %+v", err, p.profile)
	}
}
func TestProfilePortAuditFailureRollsBack(t *testing.T) {
	p := &memoryProfile{profile: Profile{UserID: "u", Revision: "0", UILocale: "zh-CN"}, auditError: errors.New("audit unavailable")}
	s := profilePortService(p)
	_, err := s.UpdateProfile(context.Background(), Session{IdentityDomain: Merchant, UserID: "u"}, ProfileInput{Nickname: " changed ", UILocale: "zh-CN", ExpectedRevision: "0"})
	if !errors.Is(err, p.auditError) || p.profile.Nickname != "" || p.profile.Revision != "0" {
		t.Fatalf("partial update: %v %+v", err, p.profile)
	}
}
func TestProfilePortNormalizesAndRejectsStaleRevision(t *testing.T) {
	p := &memoryProfile{profile: Profile{UserID: "u", Revision: "0", UILocale: "zh-CN"}}
	s := profilePortService(p)
	session := Session{IdentityDomain: Merchant, UserID: "u"}
	got, err := s.UpdateProfile(context.Background(), session, ProfileInput{Nickname: " changed ", UILocale: "zh-CN", ExpectedRevision: "0"})
	if err != nil || got.Nickname != "changed" || got.Revision != "1" {
		t.Fatalf("update: %+v %v", got, err)
	}
	_, err = s.UpdateProfile(context.Background(), session, ProfileInput{Nickname: "stale", UILocale: "zh-CN", ExpectedRevision: "0"})
	if !errors.Is(err, ErrConflict) || p.profile.Nickname != "changed" {
		t.Fatalf("stale update: %v %+v", err, p.profile)
	}
}
func profilePortService(p *memoryProfile) *Service {
	return &Service{cfg: Config{Now: func() time.Time { return *timeRef() }, Store: p, Transact: func(ctx context.Context, fn func(Store) error) error {
		working := *p
		err := fn(&working)
		if err == nil {
			*p = working
		}
		return err
	}}}
}

type memoryProfile struct {
	Store
	profile       Profile
	revokedOnLock bool
	auditError    error
}

func (p *memoryProfile) ReadProfile(context.Context, string) (Profile, error) { return p.profile, nil }
func (p *memoryProfile) ReadAccount(_ context.Context, domain Domain, field, value string, lock bool) (AccountRecord, error) {
	if lock && p.revokedOnLock {
		return AccountRecord{}, ErrUnauthenticated
	}
	return AccountRecord{ID: "u", Status: "active", VerifiedAt: timeRef()}, nil
}
func (p *memoryProfile) SessionValid(context.Context, Domain, string, string, int64, time.Time) (bool, error) {
	return true, nil
}
func (p *memoryProfile) SaveProfile(_ context.Context, uid, nickname, locale string) error {
	p.profile.Nickname = nickname
	p.profile.UILocale = locale
	n, _ := strconv.Atoi(p.profile.Revision)
	p.profile.Revision = strconv.Itoa(n + 1)
	return nil
}
func (p *memoryProfile) AppendAudit(context.Context, AuditRecord) error { return p.auditError }
func timeRef() *time.Time                                               { v := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC); return &v }

func TestAvatarPortWritesObjectOutsideTransaction(t *testing.T) {
	p := &memoryProfile{profile: Profile{UserID: "u", Revision: "0", UILocale: "zh-CN"}}
	s := profilePortService(p)
	inTx := false
	runner := s.cfg.Transact
	s.cfg.Transact = func(ctx context.Context, fn func(Store) error) error {
		inTx = true
		defer func() { inTx = false }()
		return runner(ctx, fn)
	}
	objects := &profileObjects{inTx: &inTx, t: t}
	s.cfg.AvatarStore = objects
	got, err := s.UploadAvatar(context.Background(), Session{IdentityDomain: Merchant, UserID: "u"}, "0", bytes.NewReader(avatarPNG(t)))
	if err != nil || got.AvatarVersion == nil || len(objects.data) == 0 {
		t.Fatalf("avatar install: %+v %v", got, err)
	}
}
func (p *memoryProfile) InsertAvatar(context.Context, string, string, string, int) error { return nil }
func (p *memoryProfile) SetAvatar(_ context.Context, _ string, version string) error {
	p.profile.AvatarVersion = &version
	p.profile.Revision = "1"
	return nil
}

type profileObjects struct {
	inTx *bool
	t    *testing.T
	data []byte
}

func (o *profileObjects) Put(_ string, data []byte) error {
	if *o.inTx {
		o.t.Error("avatar object I/O inside identity transaction")
	}
	o.data = append([]byte(nil), data...)
	return nil
}
func (o *profileObjects) Get(string) ([]byte, error) { return o.data, nil }
func (o *profileObjects) Delete(string) error        { o.data = nil; return nil }
