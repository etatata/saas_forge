package application

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"
)

// Models a transaction waiting for a connection or lock until its context ends.
type m1ContextWaitTransactions struct {
	deadline, enteredAt time.Time
}

func (s *m1ContextWaitTransactions) WithinTx(ctx context.Context, _ func(*sql.Tx) error) error {
	s.enteredAt = time.Now()
	s.deadline, _ = ctx.Deadline()
	<-ctx.Done()
	return ctx.Err()
}

func TestM1WithinTxContextBounds(t *testing.T) {
	t.Run("caller cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		transactions := &m1ContextWaitTransactions{}
		g := &m1Generator{transactions: transactions, cfg: M1GenerationConfig{DatabaseTimeout: 5 * time.Second}}
		if err := g.within(ctx, func(context.Context, *sql.Tx) error { return nil }); !errors.Is(err, context.Canceled) {
			t.Fatal("database allowance lost caller cancellation", err)
		}
	})
	t.Run("earlier caller deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		deadline, _ := ctx.Deadline()
		transactions := &m1ContextWaitTransactions{}
		g := &m1Generator{transactions: transactions, cfg: M1GenerationConfig{DatabaseTimeout: 5 * time.Second}}
		if err := g.within(ctx, func(context.Context, *sql.Tx) error { return nil }); !errors.Is(err, context.DeadlineExceeded) || !transactions.deadline.Equal(deadline) {
			t.Fatal("database allowance extended caller deadline", transactions.deadline, deadline, err)
		}
	})
	t.Run("earlier configured deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		parentDeadline, _ := ctx.Deadline()
		transactions := &m1ContextWaitTransactions{}
		allowance := 25 * time.Millisecond
		g := &m1Generator{transactions: transactions, cfg: M1GenerationConfig{DatabaseTimeout: allowance}}
		before := time.Now()
		if err := g.within(ctx, func(context.Context, *sql.Tx) error { return nil }); !errors.Is(err, context.DeadlineExceeded) || transactions.deadline.Before(before.Add(allowance)) || transactions.deadline.After(transactions.enteredAt.Add(allowance)) || !transactions.deadline.Before(parentDeadline) {
			t.Fatal("configured database deadline was ignored", transactions.deadline, parentDeadline, err)
		}
	})
}

func TestM1CanceledCallerCannotPrepareOrPost(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
		posts++
		return m1ScriptResponse(t), nil
	})}
	h, _, input := m1ScriptHandler(t, f, cfg)
	before := marketingRepairFinancialSnapshot(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.Execute(ctx, input); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled caller was allowed to prepare execution", err)
	}
	var attempts, observations, outputs int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_submission_observations),(SELECT count(*) FROM creation_stage_outputs)`).Scan(&attempts, &observations, &outputs); err != nil {
		t.Fatal(err)
	}
	if posts != 0 || attempts != 0 || observations != 0 || outputs != 0 || !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("caller cancellation created native, output or financial facts", posts, attempts, observations, outputs)
	}
}
