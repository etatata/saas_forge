package platformstore

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/platformconfig"
)

func (m *PostgresManager) StorageStatus(ctx context.Context, revision int64) (platformconfig.StorageCutoverStatus, error) {
	s, err := storageDrainState(ctx, m.db)
	if err != nil {
		return s, err
	}
	if revision == 0 {
		return s, nil
	}
	var p platformconfig.StorageProbe
	err = m.db.QueryRow(ctx, `SELECT revision,CASE WHEN error_code='cleanup_failed' THEN error_code ELSE status END,created_at+interval '1 hour' FROM platform_config_probes WHERE namespace='storage' AND revision=$1`, revision).Scan(&p.Revision, &p.Status, &p.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err == nil {
		s.Probe = &p
	}
	return s, err
}
