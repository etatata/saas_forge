package identity

import (
	"context"
	"errors"
)

// CheckReady reads schema state through infrastructure; it never migrates.
func (s *Service) CheckReady(ctx context.Context) error {
	if s == nil || s.cfg.Store == nil {
		return errors.New("identity not configured")
	}
	return s.cfg.Store.CheckReady(ctx)
}
