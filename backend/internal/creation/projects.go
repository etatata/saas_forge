package creation

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/identity"
)

// LoadProject participates in the caller's authorized transaction. It does not
// grant access from a project ID; the application must validate the session.
func (s *Service) LoadProject(ctx context.Context, store ProjectStore, wid, id string, lock bool) (string, int64, error) {
	if store == nil {
		return "", 0, ErrUnavailable
	}
	fact, err := store.ReadProject(ctx, wid, id, lock)
	return fact.Name, fact.Revision, err
}

// CreateProject owns the project and its idempotency receipt in the original tx.
func (s *Service) CreateProject(ctx context.Context, store ProjectStore, wid, uid, name, key string) (string, bool, error) {
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 255 || strings.ContainsFunc(name, unicode.IsControl) || strings.TrimSpace(key) == "" || len(key) > 128 {
		return "", false, identity.ErrInvalid
	}
	receipt, found, err := store.FindProjectReceipt(ctx, wid, uid, key)
	if err != nil {
		return "", false, err
	}
	if found {
		if receipt.Name != name {
			return "", false, identity.ErrConflict
		}
		return receipt.ID, false, nil
	}
	id := identity.NewID()
	err = store.InsertProject(ctx, wid, uid, id, name, key)
	return id, true, err
}

// AdoptProject locks the current project, invokes the asset snapshot operation,
// and advances its revision in the same transaction. A replay returns changed=false.
func (s *Service) AdoptProject(ctx context.Context, store ProjectStore, wid, project string, saveSnapshot func(int64) (bool, error)) error {
	_, revision, err := s.LoadProject(ctx, store, wid, project, true)
	if err != nil {
		return err
	}
	changed, err := saveSnapshot(revision)
	if err != nil || !changed {
		return err
	}
	return store.AdvanceProject(ctx, wid, project, revision)
}
func (s *Service) StaleStoryboard(ctx context.Context, store ProjectStore, wid, project string, revision int64) (bool, error) {
	return store.HasStaleStoryboard(ctx, wid, project, revision)
}
