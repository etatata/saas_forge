package ops

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops/permissions"
)

var ticketID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var ticketKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

type TicketInput struct {
	WorkspaceID string    `json:"workspaceId"`
	TaskID      string    `json:"taskId,omitempty"`
	Kind        string    `json:"kind"`
	Title       string    `json:"title"`
	NextStep    string    `json:"nextStep"`
	DueAt       time.Time `json:"dueAt"`
}

type Ticket struct {
	TicketInput
	ID        string    `json:"id"`
	OwnerID   string    `json:"ownerId"`
	CreatedAt time.Time `json:"createdAt"`
}

type AttributionInput struct {
	FailureRevision string `json:"failureRevision"`
	Cause           string `json:"cause"`
	EvidenceRef     string `json:"evidenceRef"`
}

type TicketAttribution struct {
	AttributionInput
	ID         string    `json:"id"`
	TicketID   string    `json:"ticketId"`
	ActorID    string    `json:"actorId"`
	RecordedAt time.Time `json:"recordedAt"`
}

type TicketStore interface {
	DBNow(context.Context) (time.Time, error)
	RequireTicketTarget(context.Context, string, string) error
	CreateTicket(context.Context, Ticket, string) (Ticket, bool, error)
	ReadTicket(context.Context, string) (Ticket, error)
	ListTickets(context.Context, string, string, int) ([]Ticket, error)
	HasTicketFailure(context.Context, Ticket, int64, time.Time) (bool, error)
	AddAttribution(context.Context, Ticket, TicketAttribution, int64, string) (TicketAttribution, bool, error)
	ListAttributions(context.Context, string, int64) ([]TicketAttribution, error)
	AuditTicket(context.Context, string, string, string, map[string]any) error
}

type TicketTransactions func(context.Context, identity.Session, string, func(TicketStore, string) error) error
type Tickets struct{ within TicketTransactions }

func NewTickets(within TicketTransactions) *Tickets { return &Tickets{within: within} }

func (s *Tickets) Create(ctx context.Context, session identity.Session, key string, in TicketInput) (Ticket, error) {
	if s == nil || s.within == nil {
		return Ticket{}, ErrUnavailable
	}
	var receipt Ticket
	err := s.within(ctx, session, permissions.TicketManage, func(store TicketStore, actor string) error {
		in.Title, in.NextStep = strings.TrimSpace(in.Title), strings.TrimSpace(in.NextStep)
		in.DueAt = in.DueAt.UTC().Truncate(time.Microsecond)
		if !ticketKey.MatchString(key) || !ticketID.MatchString(in.WorkspaceID) || (in.TaskID != "" && !ticketID.MatchString(in.TaskID)) ||
			(in.Kind != "operations" && in.Kind != "quality") || in.Title == "" || utf8.RuneCountInString(in.Title) > 120 ||
			in.NextStep == "" || utf8.RuneCountInString(in.NextStep) > 240 || in.DueAt.IsZero() {
			return kernel.ErrInvalid
		}
		if err := store.RequireTicketTarget(ctx, in.WorkspaceID, in.TaskID); err != nil {
			return err
		}
		now, err := store.DBNow(ctx)
		if err != nil {
			return err
		}
		request := Ticket{TicketInput: in, ID: kernel.NewID(), OwnerID: actor, CreatedAt: now}
		out, inserted, err := store.CreateTicket(ctx, request, key)
		if err != nil {
			return err
		}
		if out.TicketInput != in {
			return kernel.ErrConflict
		}
		if inserted {
			if err := store.AuditTicket(ctx, actor, out.ID, "ops_ticket_create", map[string]any{"workspaceId": in.WorkspaceID, "taskId": in.TaskID}); err != nil {
				return err
			}
		}
		receipt = out
		return nil
	})
	if err != nil {
		return Ticket{}, err
	}
	return receipt, nil
}

func (s *Tickets) List(ctx context.Context, session identity.Session, workspace, task string, limit int) ([]Ticket, error) {
	if s == nil || s.within == nil {
		return nil, ErrUnavailable
	}
	var out []Ticket
	err := s.within(ctx, session, permissions.TicketRead, func(store TicketStore, _ string) error {
		if (workspace != "" && !ticketID.MatchString(workspace)) || (task != "" && !ticketID.MatchString(task)) || limit < 1 || limit > 100 {
			return kernel.ErrInvalid
		}
		var err error
		out, err = store.ListTickets(ctx, workspace, task, limit)
		return err
	})
	return out, err
}

func (s *Tickets) Attribute(ctx context.Context, session identity.Session, id, key string, in AttributionInput) (TicketAttribution, error) {
	if s == nil || s.within == nil {
		return TicketAttribution{}, ErrUnavailable
	}
	var receipt TicketAttribution
	err := s.within(ctx, session, permissions.TicketAttribute, func(store TicketStore, actor string) error {
		revision, err := strconv.ParseInt(in.FailureRevision, 10, 64)
		if err != nil || revision < 1 || strconv.FormatInt(revision, 10) != in.FailureRevision || !ticketID.MatchString(id) ||
			!ticketKey.MatchString(key) || !ticketKey.MatchString(in.EvidenceRef) || !validTicketCause(in.Cause) {
			return kernel.ErrInvalid
		}
		ticket, err := store.ReadTicket(ctx, id)
		if err != nil {
			return err
		}
		now, err := store.DBNow(ctx)
		if err != nil {
			return err
		}
		exists, err := store.HasTicketFailure(ctx, ticket, revision, now)
		if err != nil {
			return err
		}
		if !exists {
			return kernel.ErrConflict
		}
		request := TicketAttribution{AttributionInput: in, ID: kernel.NewID(), TicketID: id, ActorID: actor, RecordedAt: now}
		out, inserted, err := store.AddAttribution(ctx, ticket, request, revision, key)
		if err != nil {
			return err
		}
		if out.AttributionInput != in {
			return kernel.ErrConflict
		}
		if inserted {
			if err := store.AuditTicket(ctx, actor, id, "ops_ticket_attribute", map[string]any{
				"workspaceId": ticket.WorkspaceID, "taskId": ticket.TaskID, "failureRevision": in.FailureRevision,
				"cause": in.Cause, "evidenceRef": in.EvidenceRef, "attributionId": out.ID,
			}); err != nil {
				return err
			}
		}
		receipt = out
		return nil
	})
	if err != nil {
		return TicketAttribution{}, err
	}
	return receipt, nil
}

func (s *Tickets) AttributionHistory(ctx context.Context, session identity.Session, id, failureRevision string) ([]TicketAttribution, error) {
	if s == nil || s.within == nil {
		return nil, ErrUnavailable
	}
	var history []TicketAttribution
	err := s.within(ctx, session, permissions.TicketRead, func(store TicketStore, _ string) error {
		var revision int64
		if failureRevision != "" {
			var err error
			revision, err = strconv.ParseInt(failureRevision, 10, 64)
			if err != nil || revision < 1 || strconv.FormatInt(revision, 10) != failureRevision {
				return kernel.ErrInvalid
			}
		}
		if !ticketID.MatchString(id) {
			return kernel.ErrInvalid
		}
		if _, err := store.ReadTicket(ctx, id); err != nil {
			return err
		}
		var err error
		history, err = store.ListAttributions(ctx, id, revision)
		return err
	})
	return history, err
}

func validTicketCause(cause string) bool {
	switch cause {
	case "input_authorization", "balance_budget", "parameter_capability", "rate_limit", "provider_service", "network_timeout",
		"content_review", "media_processing", "storage_persistence", "internal_execution", "user_canceled", "unknown":
		return true
	}
	return false
}
