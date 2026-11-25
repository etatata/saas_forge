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
	Metadata       []byte
}

type Adjustment struct {
	WorkspaceID string
	ActorID     string
	Amount      int64
	Reason      string
	Key         string
}

type Ledger struct {
	mu       sync.Mutex
	balances map[string]int64
	entries  map[string]Entry
}

// Port is the minimum semantic ledger capability consumed by cross-domain
// usecases. Persistence adapters implement the same append contract.
type Port interface {
	Append(string, int64, string, string, ...[]byte) (Entry, error)
}

type Reservation struct {
	ID          string
	WorkspaceID string
	Amount      int64
	Status      string
}

func NewLedger() *Ledger { return &Ledger{balances: map[string]int64{}, entries: map[string]Entry{}} }

func (l *Ledger) Append(workspaceID string, amount int64, reason, idempotencyKey string, metadata ...[]byte) (Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if existing, ok := l.entries[idempotencyKey]; ok {
		return existing, nil
	}
	if l.balances[workspaceID]+amount < 0 {
		return Entry{}, ErrInsufficient
	}
	var rawMetadata []byte
	if len(metadata) > 0 {
		rawMetadata = metadata[0]
	}
	e := Entry{ID: idempotencyKey, WorkspaceID: workspaceID, Amount: amount, Reason: reason, IdempotencyKey: idempotencyKey, Metadata: rawMetadata}
	l.entries[idempotencyKey] = e
	l.balances[workspaceID] += amount
	return e, nil
}

func (l *Ledger) Adjust(adjustment Adjustment) (Entry, error) {
	if adjustment.ActorID == "" || adjustment.Reason == "" {
		return Entry{}, errors.New("adjustment actor and reason are required")
	}
	return l.Append(adjustment.WorkspaceID, adjustment.Amount, "manual:"+adjustment.Reason, "adjustment:"+adjustment.Key)
}

func (l *Ledger) Refund(entry Entry) (Entry, error) {
	return l.Append(entry.WorkspaceID, -entry.Amount, "refund:"+entry.Reason, "refund:"+entry.ID)
}

func (l *Ledger) Balance(workspaceID string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.balances[workspaceID]
}

func (l *Ledger) Recompute(workspaceID string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	var total int64
	for _, entry := range l.entries {
		if entry.WorkspaceID == workspaceID {
			total += entry.Amount
		}
	}
	return total
}

func (l *Ledger) Reserve(workspaceID string, amount int64, idempotencyKey string) (Reservation, error) {
	if amount <= 0 {
		return Reservation{}, errors.New("reservation amount must be positive")
	}
	entry, err := l.Append(workspaceID, -amount, "reserve", "reserve:"+idempotencyKey)
	if err != nil {
		return Reservation{}, err
	}
	return Reservation{ID: entry.ID, WorkspaceID: workspaceID, Amount: amount, Status: "reserved"}, nil
}

func (l *Ledger) Settle(reservation Reservation, actual int64) error {
	if reservation.Status != "reserved" || actual < 0 || actual > reservation.Amount {
		return errors.New("invalid reservation settlement")
	}
	if actual < reservation.Amount {
		_, err := l.Append(reservation.WorkspaceID, reservation.Amount-actual, "release", "release:"+reservation.ID)
		return err
	}
	return nil
}

func (l *Ledger) Release(reservation Reservation) error {
	if reservation.Status != "reserved" {
		return errors.New("reservation is not open")
	}
	_, err := l.Append(reservation.WorkspaceID, reservation.Amount, "release", "release:"+reservation.ID)
	return err
}
