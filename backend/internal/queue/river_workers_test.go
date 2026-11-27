package queue

import (
	"context"
	"testing"
)

func TestDefaultRiverWorkersRegister(t *testing.T) {
	if _, err := RegisterDefaultWorkers(WorkerHandlers{
		AI:           func(context.Context, AIJobArgs) error { return nil },
		Email:        func(context.Context, EmailJobArgs) error { return nil },
		Payment:      func(context.Context, PaymentReconciliationJobArgs) error { return nil },
		Subscription: func(context.Context, SubscriptionReconciliationJobArgs) error { return nil },
		R2:           func(context.Context, R2BackupJobArgs) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
}
