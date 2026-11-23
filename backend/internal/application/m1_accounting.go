package application

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/billing/metering"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
)

type m1Accounting struct {
	workspaceID, taskID, repairID string
	now                           kernel.Clock
	within                        func(context.Context, func(context.Context, *sql.Tx) error) error
	taskPolicy                    func(context.Context, *sql.Tx) (m1TaskPolicy, error)
	requireCharge                 func(context.Context, *sql.Tx, creation.StageOutput) error
	repairFact                    func(context.Context, *sql.Tx, m1TaskPolicy, creation.StageOutput, billing.MarketingBudget, billing.QuoteLineSnapshot, string, string) (billing.SettlementFact, error)
}

func (g *m1Generator) accounting() m1Accounting {
	return m1Accounting{
		workspaceID: g.cfg.WorkspaceID, taskID: g.cfg.TaskID, repairID: g.cfg.RepairID,
		now: g.cfg.Clock, within: g.within, taskPolicy: g.taskPolicy,
		requireCharge: g.requireControlCharge, repairFact: g.repairSettlementFact,
	}
}

func (a m1Accounting) Reconcile(ctx context.Context) error {
	var outputs []creationstore.PublishedStageOutput
	e := a.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, e := a.taskPolicy(ctx, tx); e != nil {
			return e
		}
		var e error
		outputs, e = creationstore.New(tx, creationstore.References{}).ListTaskStageOutputs(ctx, a.workspaceID, a.taskID)
		return e
	})
	if e != nil {
		return e
	}
	for _, published := range outputs {
		if e = a.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
			policy, e := a.taskPolicy(ctx, tx)
			if e != nil {
				return e
			}
			creates := creationstore.New(tx, creationstore.References{})
			budgetTask := a.taskID
			if a.repairID != "" {
				origin, found, e := creates.FindRepairTaskOrigin(ctx, a.workspaceID, a.repairID)
				if e != nil {
					return e
				}
				if !found || origin.TaskID != a.taskID || origin.RequestID != policy.identity.RequestID || origin.ProjectID != policy.identity.ProjectID {
					return kernel.ErrConflict
				}
				budgetTask = origin.SourceTaskID
			}
			budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, a.workspaceID, budgetTask, false)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrConflict
			}
			bill := billing.New(nil, a.now)
			output := published.Output
			consumed, e := creates.StageConsumed(ctx, output.WorkspaceID, output.ID)
			if e != nil {
				return e
			}
			if consumed {
				return nil
			}
			if output.ProjectID != policy.identity.ProjectID || output.RequestID != policy.identity.RequestID {
				return kernel.ErrConflict
			}
			regeneration, regenerated, e := findRegenerationForJob(ctx, tx, output.WorkspaceID, output.JobID)
			if e != nil {
				return e
			}
			paid := regenerated && regeneration.FundingUnitID != ""
			if paid && regeneration.Kind == billing.RegenerateScriptAndStoryboard && output.Kind == "keyframe" {
				if _, _, err := paidRegenerationFunding(ctx, billingstore.New(tx), budget, regeneration); err != nil {
					return err
				}
				attempt, err := m1PublishedAttempt(ctx, tx, output)
				if err != nil {
					return err
				}
				if attempt.UnitID != regeneration.FundingUnitID || attempt.Selection.CapabilityCode != "image.generate" {
					return kernel.ErrConflict
				}
				if err := a.requireCharge(ctx, tx, output); err != nil {
					var suppressed *m1SuppressedCharge
					if errors.As(err, &suppressed) {
						return creates.SuppressStageOutput(ctx, output, published.ResultID, suppressed.proof)
					}
					return err
				}
				return creates.ConsumeStageOutput(ctx, output, published.ResultID)
			}
			fundingUnit, quote, line, e := a.publishedStageFunding(ctx, tx, budget, published)
			if e != nil {
				return e
			}
			fact, e := m1InitialSettlementFact(ctx, tx, output, budget, line, published.ResultID)
			if e != nil {
				return e
			}
			quantity := fact.Quantity
			if a.repairID != "" {
				fact, e = a.repairFact(ctx, tx, policy, output, budget, line, quantity, published.ResultID)
			} else if !paid {
				fact, e = includedRegenerationSettlementFact(ctx, tx, output, budget, line, fact)
			}
			if e != nil {
				return e
			}
			receipt, e := bill.ApplySettlementTx(ctx, billingstore.New(tx), output.WorkspaceID, quote, line.Key, published.ResultID, published.ResultID, func(ctx context.Context, wid, unit, key, proof string) (billing.SettlementFact, error) {
				if wid != output.WorkspaceID || unit != fundingUnit || key != line.Key || proof != published.ResultID {
					return billing.SettlementFact{}, kernel.ErrConflict
				}
				id, found, e := creates.FindStagePublication(ctx, wid, output.JobID)
				if e != nil {
					return billing.SettlementFact{}, e
				}
				if !found || id != proof {
					return billing.SettlementFact{}, kernel.ErrConflict
				}

				if e := a.requireCharge(ctx, tx, output); e != nil {
					return billing.SettlementFact{}, e
				}
				if a.repairID != "" {
					current, e := a.repairFact(ctx, tx, policy, output, budget, line, quantity, proof)
					if e != nil {
						return billing.SettlementFact{}, e
					}
					if current != fact {
						return billing.SettlementFact{}, kernel.ErrConflict
					}
				}
				return fact, nil
			})
			if e != nil {
				var suppressed *m1SuppressedCharge
				if errors.As(e, &suppressed) {
					return creates.SuppressStageOutput(ctx, output, published.ResultID, suppressed.proof)
				}
				return e
			}
			if a.repairID != "" && !zeroRepairSettlement(receipt) {
				return kernel.ErrConflict
			}
			if e = creates.ConsumeStageOutput(ctx, output, published.ResultID); e != nil {
				return e
			}
			return nil
		}); e != nil {
			return e
		}
	}
	return nil
}

func (a m1Accounting) publishedStageFunding(ctx context.Context, tx *sql.Tx, budget billing.MarketingBudget, published creationstore.PublishedStageOutput) (string, string, billing.QuoteLineSnapshot, error) {
	output := published.Output
	var line billing.QuoteLineSnapshot
	capability := map[string]string{"script": "script.generate", "keyframe": "image.generate", "video": "video.image_to_video"}[output.Kind]
	attempt, err := m1PublishedAttempt(ctx, tx, output)
	if err != nil {
		return "", "", line, err
	}
	if attempt.Selection.CapabilityCode != capability {
		return "", "", line, kernel.ErrConflict
	}
	if attempt.UnitID != budget.BaseUnitID {
		if a.repairID != "" {
			return "", "", line, kernel.ErrConflict
		}
		if regeneration, found, err := findRegenerationForJob(ctx, tx, output.WorkspaceID, output.JobID); err != nil {
			return "", "", line, err
		} else if found {
			quote, paidLine, err := paidRegenerationFunding(ctx, billingstore.New(tx), budget, regeneration)
			if err != nil {
				return "", "", line, err
			}
			if attempt.UnitID != regeneration.FundingUnitID || paidLine.CapabilityCode != capability ||
				attempt.Selection.CapabilityVersionID != paidLine.CapabilityVersionID || attempt.Selection.TierVersionID != paidLine.TierVersionID {
				return "", "", line, kernel.ErrConflict
			}
			return attempt.UnitID, quote, paidLine, nil
		}
		funding, err := m1PublishedRecoveryFunding(ctx, tx, budget, output, published.ResultID)
		if err != nil {
			return "", "", line, err
		}
		if attempt.UnitID != funding.UnitID || attempt.Selection.CapabilityVersionID != funding.Line.CapabilityVersionID || attempt.Selection.TierVersionID != funding.Line.TierVersionID {
			return "", "", line, kernel.ErrConflict
		}
		return funding.UnitID, funding.QuoteID, funding.Line, nil
	}
	line, err = m1StageLine(budget.Lines, capability)
	if err != nil {
		return "", "", line, err
	}
	quote, err := billingstore.New(tx).GenerationQuoteID(ctx, output.WorkspaceID, attempt.UnitID)
	return attempt.UnitID, quote, line, err
}

func m1InitialSettlementFact(ctx context.Context, tx *sql.Tx, output creation.StageOutput, budget billing.MarketingBudget, line billing.QuoteLineSnapshot, proof string) (billing.SettlementFact, error) {
	var empty billing.SettlementFact
	usage, err := m1OutputUsage(ctx, tx, output)
	if err != nil {
		return empty, err
	}
	quantity, err := metering.Quantity(line.CapabilityCode, line.Unit, metering.Facts{Outputs: 1, DurationMS: usage.VideoSeconds * 1000})
	if err != nil {
		return empty, err
	}
	if output.Kind != "script" {
		file, found, err := filevaultstore.NewGeneratedStore(tx).FindGenerated(ctx, output.WorkspaceID, output.FileVersionID)
		if err != nil {
			return empty, err
		}
		if !found || file.FileID != output.FileID || file.SHA256 != output.Digest || file.ByteSize != output.ByteSize || file.Media.Width != output.Width || file.Media.Height != output.Height {
			return empty, kernel.ErrConflict
		}
	}
	return billing.SettlementFact{
		Kind: "complete", Reason: "initial", LogicalUnitID: output.ID, OutputID: output.ID, OutputDigest: output.Digest,
		Quantity: quantity, PolicyVersion: billing.M1SettlementPolicy, ProofID: proof, RepairScopeID: budget.ID,
	}, nil
}
