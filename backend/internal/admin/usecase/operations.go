package usecase

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

type OperationRecord struct {
	ActorUserID, Action, ResourceType, ResourceID, Reason, IdempotencyKey string
	Metadata                                                              map[string]any
}

type OperationWriter interface {
	RecordOperation(context.Context, OperationRecord) error
}

type CreditsAdjuster interface {
	AdjustCredits(context.Context, string, int64, string, string) error
}

type RefundProcessor interface {
	Refund(context.Context, string) error
}

type PricePublisher interface {
	PublishPrice(context.Context, string, string, int64) error
}

var (
	ErrInvalidOperation = errors.New("admin operation requires actor, reason and resource")
	ErrOperationExists  = errors.New("admin operation already exists")
)

type Operation struct {
	ID             string
	ActorID        string
	Action         string
	Resource       string
	Reason         string
	IdempotencyKey string
	Status         string
	CreatedAt      time.Time
}

// Operations records the operator intent and lifecycle for money, credits and
// failed-job actions. The in-memory implementation is used by the bootstrap
// service and can be replaced by a SQL-backed repository without changing the
// authorization contract.
type Operations struct {
	mu       sync.Mutex
	byKey    map[string]Operation
	byID     map[string]Operation
	sequence uint64
}

func NewOperations() *Operations {
	return &Operations{byKey: map[string]Operation{}, byID: map[string]Operation{}}
}

func (s *Operations) Record(actorID, action, resource, reason, idempotencyKey string) (Operation, error) {
	if s == nil || strings.TrimSpace(actorID) == "" || strings.TrimSpace(action) == "" ||
		strings.TrimSpace(resource) == "" || strings.TrimSpace(reason) == "" || strings.TrimSpace(idempotencyKey) == "" {
		return Operation{}, ErrInvalidOperation
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.byKey[idempotencyKey]; ok {
		return existing, nil
	}
	s.sequence++
	op := Operation{
		ID:             "admin-op-" + strconv.FormatUint(s.sequence, 16),
		ActorID:        actorID,
		Action:         action,
		Resource:       resource,
		Reason:         reason,
		IdempotencyKey: idempotencyKey,
		Status:         "recorded",
		CreatedAt:      time.Now().UTC(),
	}
	s.byKey[idempotencyKey] = op
	s.byID[op.ID] = op
	return op, nil
}

func (s *Operations) List() []Operation {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]Operation, 0, len(s.byID))
	for _, op := range s.byID {
		result = append(result, op)
	}
	return result
}
