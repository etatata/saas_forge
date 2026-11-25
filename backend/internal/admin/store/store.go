// Package store persists admin audit facts and operator actions.
package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type Store struct{ q Querier }

type AuditRecord struct {
	ActorUserID  string
	WorkspaceID  string
	Action       string
	ResourceType string
	ResourceID   string
	Metadata     map[string]any
}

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
