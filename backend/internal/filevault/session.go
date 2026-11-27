package filevault

import (
	"context"
	"saasforge.local/backend/internal/kernel"
	"time"
)

// Hooks are trusted application assembly. Within must validate the original
// private session and current membership on every call, including after I/O;
// kernel.Actor only supplies attribution. All hooks use the same transaction.
type Hooks struct {
	Within      func(context.Context, kernel.Actor, string, func(UploadStore) error) error
	RetryWithin func(context.Context, kernel.Actor, string, func(RetryStore) error) error
}

type Service struct {
	store     ObjectStore
	validator Validator
	now       kernel.Clock
	slots     chan struct{}
	hooks     Hooks
}

func New(store ObjectStore, validator Validator, now func() time.Time, slots chan struct{}, hooks Hooks) *Service {
	if now == nil {
		now = kernel.NowUTC
	}
	if slots == nil {
		slots = make(chan struct{}, 2)
	}
	return &Service{store: store, validator: validator, now: now, slots: slots, hooks: hooks}
}
