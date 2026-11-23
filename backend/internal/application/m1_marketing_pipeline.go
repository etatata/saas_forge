package application

import (
	"context"
	"database/sql"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type M1MarketingRuntime struct {
	Handlers      []WorkflowStageHandler
	Reconcile     func(context.Context) error
	SuspendedWait func(context.Context, workflow.LeasedJob) (WorkflowStageDeferral, error)
}

func NewM1MarketingRuntime(transactions workflowstore.LeaseTransactions, create *creation.Service, asset *assets.Service, cfg M1GenerationConfig) (*M1MarketingRuntime, error) {
	g, e := newM1Generator(transactions, create, asset, cfg)
	if e != nil {
		return nil, e
	}
	return &M1MarketingRuntime{Handlers: g.handlers(), Reconcile: g.reconcile, SuspendedWait: g.suspendedWait}, nil
}
func (g *m1Generator) reconcile(ctx context.Context) error {
	if e := g.reconcileProtectedDeliveries(ctx); e != nil {
		return e
	}
	if e := g.maintainControlDispositions(ctx); e != nil {
		return e
	}
	accountingErr := g.accounting().Reconcile(ctx)
	if accountingErr != nil && (g.cfg.RepairID != "" || !canRetryM1Accounting(accountingErr)) {
		return m1Suspension(accountingErr)
	}
	closed, e := g.taskControlClosed(ctx)
	if e != nil {
		return e
	}
	if closed {
		return errM1GenerationSuspended
	}
	if e = g.reconcileGraphs(ctx); e != nil {
		return m1Suspension(e)
	}
	if accountingErr != nil {
		return errors.Join(errM1LocalCompositionOnly, accountingErr)
	}
	return m1Suspension(g.closeCompletedProduction(ctx))
}

func canRetryM1Accounting(err error) bool {
	var dbError interface{ SQLState() string }
	if !errors.As(err, &dbError) {
		return false
	}
	switch dbError.SQLState() {
	case "40001", "40P01": // serialization failure, deadlock
		return true
	default:
		return false
	}
}

// An authorized file read has already established the merchant liability.
// Consume the original proof before running new accounting and closure gates.
func (g *m1Generator) reconcileProtectedDeliveries(ctx context.Context) error {
	if g.cfg.RepairID != "" {
		return nil
	}
	wid := g.cfg.WorkspaceID
	var budget billing.MarketingBudget
	var line billing.QuoteLineSnapshot
	var pending []billing.PendingDelivery
	err := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		payments := billingstore.New(tx)
		var found bool
		var err error
		budget, found, err = payments.ReadMarketingBudget(ctx, wid, g.cfg.TaskID, false)
		if err != nil || !found {
			return err
		}
		line, err = m1StageLine(budget.Lines, "video.image_to_video")
		if err != nil {
			return err
		}
		pending, err = payments.PendingDeliveriesForLine(ctx, wid, budget.BaseUnitID, line.Key)
		return err
	})
	if err != nil {
		return err
	}
	bill := billing.New(nil, g.cfg.Clock)
	for _, protection := range pending {
		proof := protection.Expected.Fact.ProofID
		err = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
			creates := creationstore.New(tx, creationstore.References{})
			payments := billingstore.New(tx)
			output, found, err := creates.FindPublishedStageOutput(ctx, wid, proof)
			if err != nil {
				return err
			}
			if !found || output.Kind != "video" || output.TaskID != g.cfg.TaskID || output.ProjectID != budget.ProjectID {
				return kernel.ErrConflict
			}
			_, err = bill.ReconcileDeliveryTx(ctx, payments, wid, proof, func(ctx context.Context, workspaceID, unit, key, result string) (billing.SettlementFact, error) {
				if workspaceID != wid || unit != budget.BaseUnitID || key != line.Key || result != proof {
					return billing.SettlementFact{}, kernel.ErrConflict
				}
				fact, err := m1InitialSettlementFact(ctx, tx, output, budget, line, proof)
				if err == nil && fact != protection.Expected.Fact {
					err = kernel.ErrConflict
				}
				return fact, err
			})
			if err != nil {
				return err
			}
			consumed, err := creates.StageConsumed(ctx, wid, output.ID)
			if err != nil || consumed {
				return err
			}
			return creates.ConsumeStageOutput(ctx, output, proof)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (g *m1Generator) reconcileGraphs(ctx context.Context) error {
	return g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		bill := billing.New(nil, g.cfg.Clock)
		jobs := workflowstore.New(tx)
		preview, e := readActiveWaitRecoveryPreview(ctx, creates, jobs, g.cfg.WorkspaceID, g.cfg.TaskID)
		if e != nil {
			return e
		}
		policy, e := g.taskPolicyForConfirmer(ctx, tx, preview.ActorID, preview.UnitID)
		if e != nil {
			return e
		}
		graphs, e := jobs.TaskDAGs(ctx, g.cfg.WorkspaceID, g.cfg.TaskID)
		if e != nil {
			return e
		}
		var adoptedPreviewScope string
		var adoptedPreviewCycle int64
		for _, graph := range graphs {
			if _, e = workflow.ReconcileDAGTx(ctx, jobs, g.cfg.WorkspaceID, graph.ID); e != nil {
				return e
			}
			if graph.RootJobID == preview.RootJobID {
				adopted, err := g.reconcileWaitRecoveryPreviewTx(ctx, tx, creates, jobs, graph, preview, policy.revision)
				if err != nil {
					return err
				}
				if adopted {
					adoptedPreviewScope = graph.RootJobID
					adoptedPreviewCycle = graph.CurrentCycle
				}
			}
			if g.cfg.RepairID == "" && (graph.Scope.CommandKind == "stage_start" || graph.Scope.CommandKind == workflow.MarketingRegenerationKind) {
				facts, e := jobs.LockExecutionOutcome(ctx, g.cfg.WorkspaceID, graph.RootJobID)
				if e != nil {
					return e
				}
				if facts.Evaluation.Status == "succeeded" {
					if graph.Scope.CommandKind == workflow.MarketingRegenerationKind {
						if _, _, err := marketingPreviewOutputs(ctx, tx, creates, jobs, facts); err != nil {
							return err
						}
						continue
					}
					script, found, e := creates.FindStageOutput(ctx, g.cfg.WorkspaceID, graph.RootJobID)
					if e != nil {
						return e
					}
					if !found || script.Content == nil {
						return kernel.ErrConflict
					}
					frames := []creation.StageOutput{}
					for n, shot := range script.Content.Shots {
						var nodeJob string
						for _, node := range facts.Nodes {
							if node.Key == m1NodeKey("frame", n) {
								nodeJob = node.JobID
								break
							}
						}
						frame, found, e := creates.FindStageOutput(ctx, g.cfg.WorkspaceID, nodeJob)
						if e != nil {
							return e
						}
						if !found || frame.ItemKey != shot.ID {
							return kernel.ErrConflict
						}
						frames = append(frames, frame)
					}
					_, headErr := creates.ReadDocument(ctx, g.cfg.WorkspaceID, script.ProjectID, true)
					if headErr != nil && !errors.Is(headErr, kernel.ErrNotFound) {
						return headErr
					}
					document, e := creation.AdoptStagePreviewTx(ctx, creates, script, frames, graph.Scope.ProjectRevision, g.cfg.Clock())
					if e != nil {
						return e
					}
					if errors.Is(headErr, kernel.ErrNotFound) {
						if e = g.assets.RegisterGeneratedStoryboardDependencies(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), script.CreatorID, g.cfg.WorkspaceID, script.ProjectID, document.Content.LicenseRegion, storyboardLicenseReferences(document.Content)); e != nil {
							return e
						}
					}
				}
			}
		}
		service := New(nil, bill, g.creation, g.assets, nil, g.cfg.Clock)
		outcome, e := service.reconcileTaskOutcomeWithPreviewTx(ctx, tx, g.cfg.WorkspaceID, g.cfg.TaskID, TaskOutcomeTrigger{}, g.cfg.TrackTaskWaits, adoptedPreviewScope, adoptedPreviewCycle)
		if e != nil {
			return e
		}
		return g.closeFailedPaidRegenerationRootTx(ctx, tx, jobs, outcome)
	})
}

type m1TaskPolicy struct {
	skillVersion string
	identity     creation.RequestExecutionIdentity
	creator      string
	revision     int64
	request      creation.InputContent
}

func (g *m1Generator) taskPolicy(ctx context.Context, tx *sql.Tx) (m1TaskPolicy, error) {
	return g.taskPolicyForConfirmer(ctx, tx, "", "")
}

func (g *m1Generator) taskPolicyForConfirmer(ctx context.Context, tx *sql.Tx, confirmer, feeUnit string) (m1TaskPolicy, error) {
	task, found, e := creationstore.New(tx, creationstore.References{}).ReadTask(ctx, g.cfg.WorkspaceID, g.cfg.TaskID)
	if e != nil {
		return m1TaskPolicy{}, e
	}
	if !found {
		return m1TaskPolicy{}, kernel.ErrNotFound
	}
	return g.sourcePolicy(ctx, tx, creation.RequestExecutionIdentity{WorkspaceID: g.cfg.WorkspaceID, ProjectID: task.ProjectRef, TaskID: g.cfg.TaskID, RequestID: task.RequestID, WorkflowType: task.WorkflowType}, confirmer, feeUnit)
}

// A production storyboard is an immutable merchant confirmation, not an editor
// draft. Parsing is shared by the generation planner and its exact source gates.
func m1FrozenDocument(raw json.RawMessage) (creation.StoryboardDocument, error) {
	var doc creation.StoryboardDocument
	if json.Unmarshal(raw, &doc) != nil || !doc.Confirmed {
		return doc, kernel.ErrConflict
	}
	digest, e := creation.ValidateStoryboardContent(doc.Content)
	if e != nil || digest != doc.Digest {
		return doc, kernel.ErrConflict
	}
	return doc, nil
}
