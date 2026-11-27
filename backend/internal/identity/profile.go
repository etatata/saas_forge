package identity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"saasforge.local/backend/internal/identity/facts"
	"encoding/hex"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Profile = facts.Profile
type ProfileInput = facts.ProfileInput

func (s *Service) profile(ctx context.Context, store ProfileStore, uid string) (Profile, error) {
	p, err := store.ReadProfile(ctx, uid)
	p.AvatarUploadEnabled = s.cfg.AvatarStore != nil
	return p, err
}
func (s *Service) GetProfile(ctx context.Context, session Session) (Profile, error) {
	if _, err := s.VerifyMerchant(ctx, session, false); err != nil {
		return Profile{}, err
	}
	return s.profile(ctx, s.cfg.Store, session.UserID)
}
func (s *Service) UpdateProfile(ctx context.Context, session Session, input ProfileInput) (Profile, error) {
	input.Nickname = strings.TrimSpace(input.Nickname)
	if !validRevision(input.ExpectedRevision) || !utf8.ValidString(input.Nickname) || utf8.RuneCountInString(input.Nickname) > 80 || strings.ContainsFunc(input.Nickname, unicode.IsControl) || input.UILocale != "zh-CN" {
		return Profile{}, ErrInvalid
	}
	var result Profile
	err := s.transact(ctx, func(tx Store) error {
		if _, err := s.Bind(tx).VerifyMerchant(ctx, session, true); err != nil {
			return err
		}
		current, err := s.profile(ctx, tx, session.UserID)
		if err != nil {
			return err
		}
		if current.Revision != input.ExpectedRevision {
			return ErrConflict
		}
		if err = tx.SaveProfile(ctx, session.UserID, input.Nickname, input.UILocale); err != nil {
			return err
		}
		if err = tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Merchant, ActorID: session.UserID, Action: "profile_updated"}); err != nil {
			return err
		}
		result, err = s.profile(ctx, tx, session.UserID)
		return err
	})
	return result, err
}
func normalizedAvatar(input io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(input, 5*1024*1024+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 5*1024*1024 {
		return nil, ErrInvalid
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, ErrInvalid
	}
	source, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrInvalid
	}
	bounds := source.Bounds()
	side := min(bounds.Dx(), bounds.Dy())
	x0, y0 := bounds.Min.X+(bounds.Dx()-side)/2, bounds.Min.Y+(bounds.Dy()-side)/2
	result := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			result.Set(x, y, source.At(x0+x*side/256, y0+y*side/256))
		}
	}
	var encoded bytes.Buffer
	if err = png.Encode(&encoded, result); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}
func (s *Service) UploadAvatar(ctx context.Context, session Session, revision string, input io.Reader) (Profile, error) {
	if _, err := s.VerifyMerchant(ctx, session, false); err != nil {
		return Profile{}, err
	}
	if s.cfg.AvatarStore == nil {
		return Profile{}, ErrAvatarUnavailable
	}
	if !validRevision(revision) {
		return Profile{}, ErrInvalid
	}
	data, err := normalizedAvatar(input)
	if err != nil {
		return Profile{}, err
	}
	current, err := s.profile(ctx, s.cfg.Store, session.UserID)
	if err != nil {
		return Profile{}, err
	}
	if current.Revision != revision {
		return Profile{}, ErrConflict
	}
	version := NewID()
	key := version + ".png"
	sum := sha256.Sum256(data)
	prepared := false
	if err = s.cfg.AvatarStore.Put(key, data); err != nil {
		return Profile{}, err
	}
	var result Profile
	err = s.transact(ctx, func(tx Store) error {
		if _, err := s.Bind(tx).VerifyMerchant(ctx, session, true); err != nil {
			return err
		}
		current, err := s.profile(ctx, tx, session.UserID)
		if err != nil {
			return err
		}
		if current.Revision != revision {
			return ErrConflict
		}

		if err = tx.InsertAvatar(ctx, version, session.UserID, hex.EncodeToString(sum[:]), len(data)); err != nil {
			return err
		}
		if err = tx.SetAvatar(ctx, session.UserID, version); err != nil {
			return err
		}
		if err = tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Merchant, ActorID: session.UserID, Action: "avatar_updated"}); err != nil {
			return err
		}
		result, err = s.profile(ctx, tx, session.UserID)
		prepared = err == nil
		return err
	})
	// Once the callback completed, a Commit error may mean its acknowledgement
	// was lost. Keep the immutable object until its database reference is checked.
	if err != nil && !prepared {
		_ = s.cfg.AvatarStore.Delete(key)
	}
	return result, err
}
func (s *Service) ReadAvatar(ctx context.Context, session Session, version string) ([]byte, error) {
	p, err := s.GetProfile(ctx, session)
	if err != nil {
		return nil, err
	}
	if p.AvatarVersion == nil || *p.AvatarVersion != version {
		return nil, ErrNotFound
	}
	if s.cfg.AvatarStore == nil {
		return nil, ErrAvatarUnavailable
	}
	var hash string
	var size int
	if hash, size, err = s.cfg.Store.AvatarMetadata(ctx, version, session.UserID); err != nil {
		return nil, err
	}
	data, err := s.cfg.AvatarStore.Get(version + ".png")
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if len(data) != size || hex.EncodeToString(sum[:]) != hash {
		return nil, ErrNotFound
	}
	return data, nil
}

func validRevision(v string) bool {
	n, err := strconv.ParseInt(v, 10, 64)
	return err == nil && n >= 0 && strconv.FormatInt(n, 10) == v
}
