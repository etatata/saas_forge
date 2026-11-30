package platformconfig

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"time"
)

type StorageCutoverStatus struct {
	Phase             string        `json:"phase"`
	SourceRevision    int64         `json:"sourceRevision"`
	TargetRevision    int64         `json:"targetRevision"`
	PendingOperations int64         `json:"pendingOperations"`
	PendingUploads    int64         `json:"pendingUploads"`
	LastSignedExpiry  *time.Time    `json:"lastSignedExpiry,omitempty"`
	Probe             *StorageProbe `json:"probe,omitempty"`
}

func (m *PostgresManager) StorageStatus(ctx context.Context, revision int64) (StorageCutoverStatus, error) {
	s := StorageCutoverStatus{Phase: "active"}
	if err := m.db.QueryRow(ctx, `SELECT COALESCE((SELECT revision FROM platform_config_current WHERE namespace='storage'),0)`).Scan(&s.SourceRevision); err != nil {
		return s, err
	}
	if revision == 0 {
		return s, nil
	}
	var p StorageProbe
	err := m.db.QueryRow(ctx, `SELECT revision,CASE WHEN error_code='cleanup_failed' THEN error_code ELSE status END,created_at+interval '1 hour' FROM platform_config_probes WHERE namespace='storage' AND revision=$1`, revision).Scan(&p.Revision, &p.Status, &p.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err == nil {
		s.Probe = &p
	}
	return s, err
}
