package application

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
)

type costNoTransactions struct{}

func (costNoTransactions) WithinTx(context.Context, func(*sql.Tx) error) error {
	return billing.ErrUnavailable
}

func TestCostProducerConfigurationRejectsUnregisteredSourcesAndUnsafePolicy(t *testing.T) {
	proof := func(context.Context, *sql.Tx, billing.CostCommand) (billing.CostObservation, error) {
		return billing.CostObservation{}, kernel.ErrNotFound
	}
	base := CostAccountingConfig{Transactions: costNoTransactions{}, PolicyRef: "test:cost-policy-v1", AIProof: proof}
	for _, change := range []func(*CostAccountingConfig){
		func(c *CostAccountingConfig) { c.Transactions = nil }, func(c *CostAccountingConfig) { c.AIProof = nil }, func(c *CostAccountingConfig) { c.PolicyRef = "" },
		func(c *CostAccountingConfig) { c.PolicyRef = "https://private.invalid/policy?secret=hidden" }, func(c *CostAccountingConfig) { c.PolicyRef = strings.Repeat("x", 129) },
		func(c *CostAccountingConfig) {
			c.Operations = map[string]func(context.Context, *sql.Tx, billing.CostCommand) (billing.VerifiedCost, error){"ai": func(context.Context, *sql.Tx, billing.CostCommand) (billing.VerifiedCost, error) {
				return billing.VerifiedCost{}, nil
			}}
		},
	} {
		cfg := base
		change(&cfg)
		if _, err := NewCostAccounting(cfg); !errors.Is(err, kernel.ErrInvalid) {
			t.Fatal("unsafe financial producer configuration accepted", err)
		}
	}
}
