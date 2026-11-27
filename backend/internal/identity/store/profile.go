package store

import (
	"context"
	identity "saasforge.local/backend/internal/identity/facts"
)

func (s *Store) ReadProfile(ctx context.Context, uid string) (identity.Profile, error) {
	var p identity.Profile
	err := s.q.QueryRowContext(ctx, "SELECT id::text,email,nickname,ui_locale,profile_revision::text,avatar_version::text FROM merchant_users WHERE id::text=$1", uid).Scan(&p.UserID, &p.Email, &p.Nickname, &p.UILocale, &p.Revision, &p.AvatarVersion)
	return p, missing(err)
}
func (s *Store) SaveProfile(ctx context.Context, uid, nickname, locale string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE merchant_users SET nickname=$1,ui_locale=$2,profile_revision=profile_revision+1 WHERE id=$3", nickname, locale, uid)
	return err
}
func (s *Store) InsertAvatar(ctx context.Context, id, uid, hash string, size int) error {
	_, err := s.q.ExecContext(ctx, "INSERT INTO merchant_avatar_versions(id,user_id,sha256,byte_size) VALUES($1,$2,$3,$4)", id, uid, hash, size)
	return err
}
func (s *Store) SetAvatar(ctx context.Context, uid, version string) error {
	_, err := s.q.ExecContext(ctx, "UPDATE merchant_users SET avatar_version=$1,profile_revision=profile_revision+1 WHERE id=$2", version, uid)
	return err
}
func (s *Store) AvatarMetadata(ctx context.Context, version, uid string) (string, int, error) {
	var hash string
	var size int
	err := s.q.QueryRowContext(ctx, "SELECT sha256,byte_size FROM merchant_avatar_versions WHERE id::text=$1 AND user_id=$2", version, uid).Scan(&hash, &size)
	return hash, size, missing(err)
}
