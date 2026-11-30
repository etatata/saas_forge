package platformstore

import (
	"context"
	"errors"
	"saasforge.local/backend/internal/platformconfig"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/filevault/port"
)

var _ port.ProjectGate = (*PostgresManager)(nil)

// All admissions and maintenance transitions serialize on the namespace's
// existing publication lock. No external object requests run in this transaction.
func (m *PostgresManager) storageTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := m.begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockNamespace(ctx, tx, "storage"); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (m *PostgresManager) BeginProjectOperation(ctx context.Context, expected int64, kind string) (port.ProjectOperation, error) {
	var op port.ProjectOperation
	if expected < 0 || strings.TrimSpace(kind) == "" {
		return op, platformconfig.ErrStorageNotReady
	}
	err := m.storageTx(ctx, func(tx pgx.Tx) error {
		var err error
		op, err = m.beginOperationTx(ctx, tx, expected, kind)
		return err
	})
	if err != nil {
		return port.ProjectOperation{}, err
	}
	return op, nil
}

// WithProjectUpload commits the admission only if filevault also saves the session.
func (m *PostgresManager) WithProjectUpload(ctx context.Context, save func(pgx.Tx, port.ProjectOperation) error) error {
	return m.storageTx(ctx, func(tx pgx.Tx) error {
		op, err := m.beginOperationTx(ctx, tx, 0, "upload")
		if err != nil {
			return err
		}
		return save(tx, op)
	})
}

func (m *PostgresManager) beginOperationTx(ctx context.Context, tx pgx.Tx, expected int64, kind string) (port.ProjectOperation, error) {
	var op port.ProjectOperation
	if err := tx.QueryRow(ctx, `SELECT c.revision FROM platform_config_current c,project_storage_cutover g
     WHERE c.namespace='storage' AND g.singleton AND g.phase='active' AND ($1::bigint=0 OR c.revision=$1)`, expected).Scan(&op.Revision); err != nil {
		return op, storageGateErr(err)
	}
	cfg, _, err := m.storageConfig(ctx, tx, op.Revision)
	if err != nil {
		return op, err
	}
	op.Store, err = m.storage.makeStore(cfg)
	if err != nil {
		return op, platformconfig.ErrStorageNotReady
	}
	err = tx.QueryRow(ctx, `INSERT INTO project_storage_operations(revision,kind) VALUES($1,$2) RETURNING id::text`, op.Revision, kind).Scan(&op.ID)
	return op, err
}

func storageGateErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return platformconfig.ErrStorageNotReady
	}
	return err
}
func (m *PostgresManager) ResumeProjectUpload(ctx context.Context, id string) (port.ProjectOperation, error) {
	return m.resumeOperation(ctx, id, "upload")
}
func (m *PostgresManager) resumeOperation(ctx context.Context, id, kind string) (port.ProjectOperation, error) {
	op := port.ProjectOperation{ID: id}
	err := m.storageTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT o.revision FROM project_storage_operations o JOIN platform_config_current c ON c.namespace='storage' AND c.revision=o.revision
    WHERE o.id=$1 AND o.kind=$2 AND o.finished_at IS NULL`, id, kind).Scan(&op.Revision); err != nil {
			return storageGateErr(err)
		}
		cfg, _, err := m.storageConfig(ctx, tx, op.Revision)
		if err != nil {
			return err
		}
		op.Store, err = m.storage.makeStore(cfg)
		if err != nil {
			return platformconfig.ErrStorageNotReady
		}
		return nil
	})
	if err != nil {
		return port.ProjectOperation{}, err
	}
	return op, nil
}
func (m *PostgresManager) RegisterProjectSignature(ctx context.Context, id string, expiry time.Time) error {
	return m.storageTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE project_storage_operations o SET signed_until=GREATEST(o.signed_until,$2)
    FROM platform_config_current c,project_storage_cutover g WHERE c.namespace='storage' AND c.revision=o.revision AND g.singleton AND g.phase='active'
    AND o.id=$1 AND o.finished_at IS NULL AND $2::timestamptz>clock_timestamp()`, id, expiry)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return platformconfig.ErrStorageNotReady
		}
		return nil
	})
}
func (m *PostgresManager) FinishProjectOperation(ctx context.Context, id string) error {
	return m.storageTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE project_storage_operations SET finished_at=COALESCE(finished_at,clock_timestamp()) WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return platformconfig.ErrStorageNotReady
		}
		return nil
	})
}

func (m *PostgresManager) ChangeStorageMaintenance(ctx context.Context, action string, target, expected int64, actor, reason, key string) error {
	if target < 1 || expected < 0 || key == "" || strings.TrimSpace(reason) == "" {
		return platformconfig.ErrIdempotency
	}
	return m.storageTx(ctx, func(tx pgx.Tx) error {
		state, err := storageDrainState(ctx, tx)
		if err != nil {
			return err
		}
		if state.SourceRevision != expected {
			return platformconfig.ErrRevisionConflict
		}
		var priorTarget int64
		err = tx.QueryRow(ctx, `SELECT revision FROM platform_config_audit_events WHERE namespace='storage' AND action=$1 AND idempotency_key=$2`, "maintenance_"+action, key).Scan(&priorTarget)
		if err == nil {
			if priorTarget != target {
				return platformconfig.ErrRevisionConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		phase := state.Phase
		switch action {
		case "open":
			if phase != "active" || target == expected {
				return platformconfig.ErrStorageNotReady
			}
			if err := m.requireStorageProbe(ctx, tx, target); err != nil {
				return err
			}
			phase = "draining"
		case "cancel":
			if phase == "active" || target != state.TargetRevision {
				return platformconfig.ErrStorageNotReady
			}
			phase = "active"
		case "confirm":
			if phase != "draining" || target != state.TargetRevision || state.PendingOperations > 0 || state.PendingUploads > 0 || state.LastSignedExpiry != nil {
				return platformconfig.ErrStorageNotReady
			}
			phase = "confirmed"
		default:
			return platformconfig.ErrStorageNotReady
		}
		savedTarget := target
		if phase == "active" {
			savedTarget = 0
		}
		if _, err = tx.Exec(ctx, `UPDATE project_storage_cutover SET phase=$1,source_revision=$2,target_revision=$3 WHERE singleton`, phase, expected, savedTarget); err != nil {
			return err
		}
		return storageAudit(ctx, tx, target, actor, "maintenance_"+action, reason, phase, key)
	})
}
func storageDrainState(ctx context.Context, q storageRow) (platformconfig.StorageCutoverStatus, error) {
	var s platformconfig.StorageCutoverStatus
	err := q.QueryRow(ctx, `WITH active AS (SELECT COALESCE((SELECT revision FROM platform_config_current WHERE namespace='storage'),0) AS rev)
 SELECT g.phase, a.rev, g.target_revision, counts.operations,counts.uploads,counts.expiry
 FROM project_storage_cutover g,active a,
 LATERAL (SELECT count(*) FILTER(WHERE finished_at IS NULL AND kind<>'upload') AS operations,
                 count(*) FILTER(WHERE finished_at IS NULL AND kind='upload') AS uploads,
                 max(signed_until) FILTER(WHERE signed_until>clock_timestamp()) AS expiry
          FROM project_storage_operations WHERE revision=a.rev) counts WHERE g.singleton`).Scan(&s.Phase, &s.SourceRevision, &s.TargetRevision, &s.PendingOperations, &s.PendingUploads, &s.LastSignedExpiry)
	return s, err
}

// SetStorageInventory supplies filevault's in-transaction historical file check.
func (m *PostgresManager) SetStorageInventory(check func(context.Context, pgx.Tx) (bool, error)) {
	m.hasProjectFiles = check
}

func (m *PostgresManager) authorizeSwitch(ctx context.Context, tx pgx.Tx, target, expected int64) error {
	if err := m.requireStorageProbe(ctx, tx, target); err != nil {
		return err
	}
	s, err := storageDrainState(ctx, tx)
	if err != nil {
		return err
	}
	if s.SourceRevision != expected || target == expected {
		return platformconfig.ErrRevisionConflict
	}
	if expected == 0 && s.Phase == "active" {
		if m.hasProjectFiles == nil {
			return platformconfig.ErrStorageNotReady
		}
		has, err := m.hasProjectFiles(ctx, tx)
		if err != nil {
			return err
		}
		if !has {
			return nil
		}
	}
	if s.Phase != "confirmed" || s.TargetRevision != target || s.PendingOperations != 0 || s.PendingUploads != 0 || s.LastSignedExpiry != nil {
		return platformconfig.ErrStorageNotReady
	}
	return nil
}

func recordStorageSwitch(ctx context.Context, tx pgx.Tx, rev, target, expected int64, action, key string) error {
	if _, err := tx.Exec(ctx, `UPDATE project_storage_cutover SET phase='active',source_revision=$1,target_revision=0 WHERE singleton`, rev); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE platform_config_audit_events SET metadata=jsonb_build_object('targetRevision',$1::bigint,'expectedRevision',$2::bigint)
 WHERE namespace='storage' AND action=$3 AND idempotency_key=$4`, target, expected, action, key)
	return err
}
func checkStorageReplay(ctx context.Context, tx pgx.Tx, target, expected int64, action, key string) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform_config_audit_events WHERE namespace='storage' AND action=$3 AND idempotency_key=$4
 AND metadata ->> 'targetRevision' = $1::bigint::text AND metadata ->> 'expectedRevision' = $2::bigint::text)`, target, expected, action, key).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return platformconfig.ErrRevisionConflict
	}
	return nil
}
