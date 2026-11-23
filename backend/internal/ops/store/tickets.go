package opsstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
)

type TicketAdminTransactions interface {
	WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
}

type TicketAudit func(context.Context, *sql.Tx, string, string, string, map[string]any) error

type ticketStore struct {
	*Store
	audit TicketAudit
}

func NewTickets(auth TicketAdminTransactions, audit TicketAudit) *ops.Tickets {
	if auth == nil || audit == nil {
		return ops.NewTickets(nil)
	}
	return ops.NewTickets(func(ctx context.Context, session identity.Session, permission string, fn func(ops.TicketStore, string) error) error {
		return auth.WithAdminTx(ctx, session, permission, func(tx *sql.Tx, actor string) error {
			return fn(ticketStore{New(tx), audit}, actor)
		})
	})
}

func (s ticketStore) RequireTicketTarget(ctx context.Context, wid, task string) error {
	if err := s.RequireCreditWorkspace(ctx, wid); err != nil {
		return err
	}
	if task == "" {
		return nil
	}
	var exists bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM creation_ticket_task_sources WHERE workspace_id=$1 AND id=$2)`, wid, task).Scan(&exists)
	if err == nil && !exists {
		return kernel.ErrNotFound
	}
	return err
}

const ticketColumns = `id::text,workspace_id::text,COALESCE(task_id::text,''),kind,title,next_step,due_at,owner_id::text,created_at`

func scanTicket(row interface{ Scan(...any) error }) (ops.Ticket, error) {
	var out ops.Ticket
	err := row.Scan(&out.ID, &out.WorkspaceID, &out.TaskID, &out.Kind, &out.Title, &out.NextStep, &out.DueAt, &out.OwnerID, &out.CreatedAt)
	out.DueAt, out.CreatedAt = out.DueAt.UTC(), out.CreatedAt.UTC()
	return out, err
}

func (s ticketStore) CreateTicket(ctx context.Context, in ops.Ticket, key string) (ops.Ticket, bool, error) {
	out, err := scanTicket(s.tx.QueryRowContext(ctx, `INSERT INTO ops_tickets
 (id,workspace_id,task_id,kind,title,next_step,due_at,owner_id,created_by,action_key,created_at)
 VALUES ($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$8,$9,$10)
 ON CONFLICT (created_by,action_key) DO NOTHING RETURNING `+ticketColumns,
		in.ID, in.WorkspaceID, in.TaskID, in.Kind, in.Title, in.NextStep, in.DueAt, in.OwnerID, key, in.CreatedAt))
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err == nil, err
	}
	out, err = scanTicket(s.tx.QueryRowContext(ctx, `SELECT `+ticketColumns+` FROM ops_tickets WHERE created_by=$1 AND action_key=$2`, in.OwnerID, key))
	return out, false, err
}

func (s ticketStore) ReadTicket(ctx context.Context, id string) (ops.Ticket, error) {
	out, err := scanTicket(s.tx.QueryRowContext(ctx, `SELECT `+ticketColumns+` FROM ops_tickets WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return out, kernel.ErrNotFound
	}
	return out, err
}

func (s ticketStore) ListTickets(ctx context.Context, workspace, task string, limit int) ([]ops.Ticket, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT `+ticketColumns+` FROM ops_tickets
  WHERE (NULLIF($1,'')::uuid IS NULL OR workspace_id=$1::uuid)
   AND (NULLIF($2,'')::uuid IS NULL OR task_id=$2::uuid)
  ORDER BY created_at DESC,id DESC LIMIT $3`, workspace, task, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ops.Ticket{}
	for rows.Next() {
		ticket, err := scanTicket(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ticket)
	}
	return out, rows.Err()
}

func (s ticketStore) HasTicketFailure(ctx context.Context, ticket ops.Ticket, revision int64, at time.Time) (bool, error) {
	if ticket.TaskID == "" {
		return false, nil
	}
	var exists bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM creation_ticket_failure_sources
 WHERE workspace_id=$1 AND video_task_id=$2 AND revision=$3 AND recorded_at<=$4)`, ticket.WorkspaceID, ticket.TaskID, revision, at).Scan(&exists)
	return exists, err
}

const attributionColumns = `id::text,ticket_id::text,actor_id::text,failure_revision::text,cause,evidence_ref,recorded_at`

func scanAttribution(row interface{ Scan(...any) error }) (ops.TicketAttribution, error) {
	var out ops.TicketAttribution
	err := row.Scan(&out.ID, &out.TicketID, &out.ActorID, &out.FailureRevision, &out.Cause, &out.EvidenceRef, &out.RecordedAt)
	out.RecordedAt = out.RecordedAt.UTC()
	return out, err
}

func (s ticketStore) ListAttributions(ctx context.Context, id string, revision int64) ([]ops.TicketAttribution, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT `+attributionColumns+` FROM ops_ticket_attributions
	WHERE ticket_id=$1 AND ($2::bigint=0 OR failure_revision=$2)
	ORDER BY recorded_at DESC,sequence DESC LIMIT 100`, id, revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := []ops.TicketAttribution{}
	for rows.Next() {
		item, err := scanAttribution(rows)
		if err != nil {
			return nil, err
		}
		history = append(history, item)
	}
	return history, rows.Err()
}

func (s ticketStore) AddAttribution(ctx context.Context, ticket ops.Ticket, in ops.TicketAttribution, rev int64, key string) (ops.TicketAttribution, bool, error) {
	out, err := scanAttribution(s.tx.QueryRowContext(ctx, `INSERT INTO ops_ticket_attributions
 (id,ticket_id,workspace_id,task_id,failure_revision,cause,evidence_ref,actor_id,action_key,recorded_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
 ON CONFLICT (ticket_id,actor_id,action_key) DO NOTHING RETURNING `+attributionColumns,
		in.ID, ticket.ID, ticket.WorkspaceID, ticket.TaskID, rev, in.Cause, in.EvidenceRef, in.ActorID, key, in.RecordedAt))
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err == nil, err
	}
	out, err = scanAttribution(s.tx.QueryRowContext(ctx, `SELECT `+attributionColumns+` FROM ops_ticket_attributions
 WHERE ticket_id=$1 AND actor_id=$2 AND action_key=$3`, ticket.ID, in.ActorID, key))
	return out, false, err
}

func (s ticketStore) AuditTicket(ctx context.Context, actor, id, action string, details map[string]any) error {
	return s.audit(ctx, s.tx, actor, id, action, details)
}
