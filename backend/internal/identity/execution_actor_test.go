package identity

import (
	"context"
	"errors"
	"testing"

	"saasforge.local/backend/internal/identity/facts"
)

type executionActorMemory struct {
	status           string
	missing, locked  bool
	lockErr, readErr error
	afterLock        func()
}

func (m *executionActorMemory) LockMerchantAccounts(_ context.Context, ids []string) ([]string, error) {
	if len(ids) != 1 || ids[0] != "actor" {
		return nil, ErrInvalid
	}
	if m.lockErr != nil {
		return nil, m.lockErr
	}
	if m.missing {
		return nil, nil
	}
	m.locked = true
	if m.afterLock != nil {
		m.afterLock()
	}
	return []string{"actor"}, nil
}

func (m *executionActorMemory) ReadMerchantUser(_ context.Context, id string) (facts.MerchantUserRecord, error) {
	if !m.locked || id != "actor" {
		return facts.MerchantUserRecord{}, ErrConflict
	}
	return facts.MerchantUserRecord{User: facts.MerchantUserSummary{ID: id, Status: m.status}}, m.readErr
}

func TestExecutionActorChecksCurrentStatusAfterLock(t *testing.T) {
	m := &executionActorMemory{status: "active"}
	allowed, err := LockMerchantExecutionActor(context.Background(), m, "actor")
	if err != nil || !allowed {
		t.Fatalf("active actor rejected: allowed=%v err=%v", allowed, err)
	}
	m.locked = false
	m.afterLock = func() { m.status = "disabled" }
	allowed, err = LockMerchantExecutionActor(context.Background(), m, "actor")
	if err != nil || allowed {
		t.Fatalf("actor disabled during lock wait accepted: allowed=%v err=%v", allowed, err)
	}
}

func TestExecutionActorKeepsMissingAndPersistenceErrorsDistinct(t *testing.T) {
	storageErr := errors.New("identity storage unavailable")
	for _, tt := range []struct {
		name  string
		store *executionActorMemory
		want  error
	}{
		{"missing", &executionActorMemory{missing: true}, ErrForbidden},
		{"lock failure", &executionActorMemory{lockErr: storageErr}, storageErr},
		{"read failure", &executionActorMemory{status: "active", readErr: storageErr}, storageErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			allowed, err := LockMerchantExecutionActor(context.Background(), tt.store, "actor")
			if allowed || !errors.Is(err, tt.want) {
				t.Fatalf("allowed=%v err=%v want=%v", allowed, err, tt.want)
			}
		})
	}
}
