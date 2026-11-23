package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

type BatchMarketingPlanInput struct {
	creation.VariantTaskInput
	Shared   []billing.QuoteLineSpec
	Variants map[string][]billing.QuoteLineSpec
}

type BatchMarketingPlanConfirmation struct {
	Set  creation.VariantTaskSet
	Plan billing.MarketingBatchPlan
}

func (s *Service) ConfirmVariantTasks(ctx context.Context, session identity.Session, wid string, in creation.VariantTaskInput) (creation.VariantTaskSet, error) {
	if s == nil || s.transactions == nil || s.creation == nil {
		return creation.VariantTaskSet{}, identity.ErrInvalid
	}
	var out creation.VariantTaskSet
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		var err error
		out, err = s.creation.ConfirmVariantTasksTx(ctx, creationstore.New(tx, creationstore.References{}), session, wid, in)
		return err
	})
	if err != nil {
		return creation.VariantTaskSet{}, err
	}
	return out, nil
}

// ConfirmBatchMarketingPlan freezes the shared and per-variant billing scopes
// in the same transaction as child identity materialization. The plan is
// supplied by server-side catalog facts and is never accepted from a browser.
func (s *Service) ConfirmBatchMarketingPlan(ctx context.Context, session identity.Session, wid string, in BatchMarketingPlanInput) (BatchMarketingPlanConfirmation, error) {
	if s == nil || s.transactions == nil || s.creation == nil {
		return BatchMarketingPlanConfirmation{}, identity.ErrInvalid
	}
	var out BatchMarketingPlanConfirmation
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		set, err := s.creation.ConfirmVariantTasksTx(ctx, creationstore.New(tx, creationstore.References{}), session, wid, in.VariantTaskInput)
		if err != nil {
			return err
		}
		plan, err := billing.PlanMarketingBatch(in.Shared, in.Variants)
		if err != nil {
			return err
		}
		out = BatchMarketingPlanConfirmation{Set: set, Plan: plan}
		return nil
	})
	if err != nil {
		return BatchMarketingPlanConfirmation{}, err
	}
	return out, nil
}
