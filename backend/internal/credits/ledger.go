package credits

import (
	"errors"
	"sync"
)

var ErrInsufficient = errors.New("insufficient credits")

type Entry struct {
	ID             string
	WorkspaceID    string
	Amount         int64
	Reason         string
	IdempotencyKey string
}

type Ledger struct {
	mu       sync.Mutex
	balances map[string]int64
	entries  map[string]Entry
}

func NewLedger() *Ledger { return &Ledger{balances: map[string]int64{}, entries: map[string]Entry{}} }

func (l *Ledger) Append(workspaceID string, amount int64, reason, idempotencyKey string) (Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if existing, ok := l.entries[idempotencyKey]; ok {
		return existing, nil
	}
	if l.balances[workspaceID]+amount < 0 {
		return Entry{}, ErrInsufficient
	}
	e := Entry{ID: idempotencyKey, WorkspaceID: workspaceID, Amount: amount, Reason: reason, IdempotencyKey: idempotencyKey}
	l.entries[idempotencyKey] = e
	l.balances[workspaceID] += amount
	return e, nil
}

func (l *Ledger) Balance(workspaceID string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.balances[workspaceID]
}
