// Package store persists admin audit facts and operator actions.
package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	adminusecase "saasforge.local/backend/internal/admin/usecase"
)

type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type Store struct{ q Querier }

type AuditRecord = adminusecase.AuditRecord
type OperationRecord = adminusecase.OperationRecord

var _ adminusecase.Auditor = (*Store)(nil)
var _ adminusecase.OperationWriter = (*Store)(nil)

func New(q Querier) *Store { return &Store{q: q} }

func (s *Store) AppendAudit(ctx context.Context, record AuditRecord) error {
	if s == nil || s.q == nil {
		return errors.New("admin repository is required")
	}
	if record.ActorUserID == "" || record.Action == "" || record.ResourceType == "" {
		return errors.New("admin audit fields are required")
	}
	metadata, err := json.Marshal(record.Metadata)
	if err != nil {
		return err
	}
	_, err = s.q.Exec(ctx, `
		INSERT INTO audit_events (actor_user_id, workspace_id, action, resource_type, resource_id, metadata)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, $3, $4, NULLIF($5, ''), $6::jsonb)`,
		record.ActorUserID, record.WorkspaceID, record.Action, record.ResourceType, record.ResourceID, metadata)
	return err
}

func (s *Store) RecordOperation(ctx context.Context, record adminusecase.OperationRecord) error {
	if s == nil || s.q == nil {
		return errors.New("admin repository is required")
	}
	if record.ActorUserID == "" || record.Action == "" || record.ResourceType == "" || record.IdempotencyKey == "" {
		return errors.New("admin operation fields are required")
	}
	metadata, err := json.Marshal(record.Metadata)
	if err != nil {
		return err
	}
	_, err = s.q.Exec(ctx, `
		INSERT INTO admin_operations (actor_user_id, action, resource_type, resource_id, reason, idempotency_key, status, metadata)
		VALUES ($1::uuid, $2, $3, NULLIF($4, ''), $5, $6, 'recorded', $7::jsonb)
		ON CONFLICT (idempotency_key) DO UPDATE SET idempotency_key = admin_operations.idempotency_key`,
		record.ActorUserID, record.Action, record.ResourceType, record.ResourceID, record.Reason, record.IdempotencyKey, metadata)
	return err
}
