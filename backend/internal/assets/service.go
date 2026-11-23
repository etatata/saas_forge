package assets

import (
	"context"
	"io"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

type record = filevault.Record

func (s *Service) enabled() bool {
	return s != nil && s.config.Transactions != nil && s.store != nil && s.validator != nil
}
func (s *Service) with(ctx context.Context, session identity.Session, wid string, fn func(Store) error) error {
	if !s.enabled() {
		return ErrUnavailable
	}
	return s.config.Transactions(ctx, session, wid, fn)
}
func assetAudit(ctx context.Context, tx Store, session identity.Session, wid, id, action string) error {
	_, err := tx.AppendAudit(ctx, identity.NewID(), session.UserID, wid, id, action)
	return err
}
func (s *Service) vault(session identity.Session) *filevault.Service {
	if s == nil {
		return filevault.New(nil, nil, nil, nil, filevault.Hooks{})
	}
	hooks := filevault.Hooks{}
	if s.config.UploadHooks != nil {
		hooks = s.config.UploadHooks(session)
	}
	return filevault.New(s.store, s.validator, s.now, s.slots, hooks)
}
func actor(session identity.Session) kernel.Actor {
	return kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID}
}
func (s *Service) load(ctx context.Context, tx Store, user, wid, id string) (record, error) {
	return tx.LockUpload(ctx, user, wid, id)
}
func (s *Service) loadVisible(ctx context.Context, tx Store, wid, id string) (record, error) {
	return s.load(ctx, tx, "", wid, id)
}
func (s *Service) Create(ctx context.Context, session identity.Session, wid string, in Input, key string) (Upload, error) {
	if in.RightsBasis != "self_owned" && in.RightsBasis != "synthetic" {
		return Upload{}, identity.ErrInvalid
	}
	return s.vault(session).Create(ctx, actor(session), wid, in, key)
}
func (s *Service) Get(ctx context.Context, session identity.Session, wid, id string) (Upload, error) {
	return s.vault(session).Get(ctx, actor(session), wid, id)
}
func (s *Service) Put(ctx context.Context, session identity.Session, wid, id string, in io.Reader) (Upload, error) {
	return s.vault(session).Put(ctx, actor(session), wid, id, in)
}
func (s *Service) Complete(ctx context.Context, session identity.Session, wid, id string) (Upload, error) {
	return s.vault(session).Complete(ctx, actor(session), wid, id)
}

// ReadLocalArtifact reads a replica selected by a trusted, authorized use case.
// The caller supplies the recorded replica facts and revalidates access before
// releasing the bytes. This capability uses the API's existing private store.
func (s *Service) ReadLocalArtifact(replica filevault.FileFact) ([]byte, error) {
	if !s.enabled() || s.store.Provider() != "local-development" {
		return nil, filevault.ErrUnavailable
	}
	return filevault.ReadVerified(s.store, replica.StorageKey, replica.SHA256, replica.ByteSize)
}
