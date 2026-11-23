package application

import (
	"context"
	"database/sql"
	"maps"

	aireadmodel "dianying.local/backend/internal/ai/readmodel"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type CostTransactions interface {
	WithinTx(context.Context, func(*sql.Tx) error) error
}

// Proof resolvers are registered server-side consumers of protected financial
// evidence. They must bind evidence to the exact command source/component; they
// do not receive arbitrary request bodies and must perform no external I/O.
type CostAccountingConfig struct {
	Transactions    CostTransactions
	PolicyRef       string
	AIProof         func(context.Context, *sql.Tx, billing.CostCommand) (billing.CostObservation, error)
	Operations      map[string]func(context.Context, *sql.Tx, billing.CostCommand) (billing.VerifiedCost, error)
	AllocationProof func(context.Context, *sql.Tx, billing.CostAllocationCommand) (billing.VerifiedCostAllocation, error)
}
type CostAccounting struct{ config CostAccountingConfig }

func NewCostAccounting(cfg CostAccountingConfig) (*CostAccounting, error) {
	if cfg.Transactions == nil || !billing.ValidCostPolicyRef(cfg.PolicyRef) || (cfg.AIProof == nil && len(cfg.Operations) == 0 && cfg.AllocationProof == nil) {
		return nil, kernel.ErrInvalid
	}
	for kind, fn := range cfg.Operations {
		if (kind != "media" && kind != "storage" && kind != "delivery" && kind != "payment" && kind != "labor") || fn == nil {
			return nil, kernel.ErrInvalid
		}
	}
	cfg.Operations = maps.Clone(cfg.Operations)
	return &CostAccounting{config: cfg}, nil
}

func costAllocationTargets(ctx context.Context, tx *sql.Tx, event billing.CostEvent, shares []billing.CostShare) error {
	if len(shares) == 0 {
		return nil
	}
	queries := workflowstore.NewCostQueries(tx)
	wanted := make([]workflow.CostTarget, 0, len(shares))
	taskIDs := map[string]bool{}
	for _, share := range shares {
		wanted = append(wanted, workflow.CostTarget{UnitID: share.UnitID, TaskID: share.TaskID})
		taskIDs[share.TaskID] = true
	}
	found, err := queries.ReadCostTargets(ctx, event.Origin.WorkspaceID, wanted)
	if err != nil {
		return err
	}
	if len(found) != len(wanted) {
		return kernel.ErrConflict
	}
	sourceTasks := []string{}
	if event.Origin.UnitID != "" {
		sourceTasks, err = queries.ReadBillingCostTasks(ctx, event.Origin.WorkspaceID, event.Origin.UnitID)
		if err != nil {
			return err
		}
		if len(sourceTasks) == 0 {
			return kernel.ErrConflict
		}
		for _, id := range sourceTasks {
			taskIDs[id] = true
		}
	}
	ids := make([]string, 0, len(taskIDs))
	for id := range taskIDs {
		ids = append(ids, id)
	}
	metadata, err := creationstore.New(tx, creationstore.References{}).ReadCostTaskMetadata(ctx, event.Origin.WorkspaceID, ids)
	if err != nil {
		return err
	}
	if len(metadata) != len(ids) {
		return kernel.ErrConflict
	}
	tasks := map[string]creation.CostTaskMetadata{}
	for _, item := range metadata {
		tasks[item.ID] = item
	}
	requests := map[string]bool{}
	for _, id := range sourceTasks {
		requests[tasks[id].RequestID] = true
	}
	for _, share := range shares {
		target := tasks[share.TaskID]
		if (target.Kind != "single" && target.Kind != "variant") || (len(sourceTasks) > 0 && !requests[target.RequestID]) {
			return kernel.ErrConflict
		}
	}
	return nil
}

func (s *CostAccounting) Allocate(ctx context.Context, command billing.CostAllocationCommand) (billing.CostAllocationReceipt, error) {
	if s == nil || s.config.Transactions == nil || s.config.AllocationProof == nil {
		return billing.CostAllocationReceipt{}, billing.ErrUnavailable
	}
	var out billing.CostAllocationReceipt
	err := s.config.Transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		verify := func(ctx context.Context, _ billing.CostEvent, in billing.CostAllocationCommand) (billing.VerifiedCostAllocation, error) {
			p, err := s.config.AllocationProof(ctx, tx, in)
			p.PolicyRef = s.config.PolicyRef
			return p, err
		}
		targets := func(ctx context.Context, event billing.CostEvent, shares []billing.CostShare) error {
			return costAllocationTargets(ctx, tx, event, shares)
		}
		var err error
		out, err = billing.AllocateCostTx(ctx, billingstore.New(tx), command, verify, targets)
		return err
	})
	if err != nil {
		return billing.CostAllocationReceipt{}, err
	}
	return out, nil
}

func (s *CostAccounting) LinkLedger(ctx context.Context, in billing.CostLedgerLink) error {
	if s == nil || s.config.Transactions == nil {
		return billing.ErrUnavailable
	}
	return s.config.Transactions.WithinTx(ctx, func(tx *sql.Tx) error { return billing.LinkCostLedgerTx(ctx, billingstore.New(tx), in) })
}

// Record persists verified cost even after the corresponding execution stops.
// This is an internal producer port, not a merchant/admin HTTP capability.
func (s *CostAccounting) Record(ctx context.Context, command billing.CostCommand) (billing.CostReceipt, error) {
	if s == nil || s.config.Transactions == nil {
		return billing.CostReceipt{}, billing.ErrUnavailable
	}
	var out billing.CostReceipt
	err := s.config.Transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		verify := func(ctx context.Context, in billing.CostCommand) (billing.VerifiedCost, error) {
			if in.SourceKind != "ai" {
				fn := s.config.Operations[in.SourceKind]
				if fn == nil {
					return billing.VerifiedCost{}, billing.ErrUnavailable
				}
				v, err := fn(ctx, tx, in)
				v.PolicyRef = s.config.PolicyRef
				return v, err
			}
			if s.config.AIProof == nil {
				return billing.VerifiedCost{}, billing.ErrUnavailable
			}
			queries := aireadmodel.NewCostQueries(tx)
			a, found, err := queries.ReadCostSource(ctx, in.WorkspaceID, in.SourceID)
			if err != nil {
				return billing.VerifiedCost{}, err
			}
			if !found {
				return billing.VerifiedCost{}, kernel.ErrNotFound
			}
			observation, err := s.config.AIProof(ctx, tx, in)
			if err != nil {
				return billing.VerifiedCost{}, err
			}
			return billing.VerifiedCost{Origin: billing.CostOrigin{WorkspaceID: a.WorkspaceID, SourceKind: "ai", SourceID: a.AttemptID, UnitID: a.UnitID, Provider: a.Provider, AccountRef: a.AccountRef, Region: a.Region, RequestKey: a.RequestKey, Component: in.Component, OccurredAt: a.OccurredAt}, CostObservation: observation, ExternalID: a.ExternalID, PolicyRef: s.config.PolicyRef}, nil
		}
		var err error
		out, err = billing.RecordCostTx(ctx, billingstore.New(tx), command, verify)
		return err
	})
	if err != nil {
		return billing.CostReceipt{}, err
	}
	return out, nil
}
