package billingstore

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"strings"
)

// RequireGenerationAuthority reads the original confirmed unit and reservation,
// without reversing the wallet/project lock order during a worker preflight.
func (s *Store) RequireGenerationAuthority(ctx context.Context, wid, unit string) error {
	var allowed bool
	e := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_units u JOIN billing_reservations r ON r.workspace_id=u.workspace_id AND r.billing_unit_id=u.id AND r.kind='generation' WHERE u.workspace_id=$1 AND u.id=$2 AND u.quote_status='confirmed' AND r.status='open')`, wid, unit).Scan(&allowed)
	if e != nil {
		return e
	}
	if !allowed {
		return kernel.ErrConflict
	}
	return nil
}

func (s *Store) GenerationQuoteID(ctx context.Context, wid, unit string) (string, error) {
	var key string
	e := s.tx.QueryRowContext(ctx, `SELECT business_key FROM billing_units WHERE workspace_id=$1 AND id=$2 AND quote_status='confirmed'`, wid, unit).Scan(&key)
	if e != nil {
		return "", e
	}
	if !strings.HasPrefix(key, "quote:") {
		return "", kernel.ErrConflict
	}
	return strings.TrimPrefix(key, "quote:"), nil
}
