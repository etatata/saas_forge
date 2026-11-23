package application

import (
	"context"
	"database/sql"
	"errors"
	"sort"

	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type WorkFileResource = media.WorkFileResource
type WorkFilePurpose = media.WorkFilePurpose

const (
	WorkReviewPlayback   = media.WorkReviewPlayback
	WorkOriginalDownload = media.WorkOriginalDownload
	WorkExport           = media.WorkExport
)

var ErrWorkFileUnavailable = media.ErrUnavailable

type workFileFundingMode uint8

const (
	checkWorkFunding workFileFundingMode = iota
	prepareWorkRead
	protectWorkRead
)

// RequireWorkFileAccess checks current M1 authorization for one precise use of a
// recorded local work. It returns no byte handle and makes no billing changes.
func (s *Service) RequireWorkFileAccess(ctx context.Context, session identity.Session, wid string, ref media.WorkFileResource, use media.WorkFilePurpose) error {
	_, err := s.authorizeWorkFile(ctx, session, wid, ref, use, checkWorkFunding, filevault.FileFact{})
	return err
}

// ReadWorkFile serves exact local bytes for the merchant proxy. Both checks use
// a fresh authorization transaction so the storage read holds no database locks.
func (s *Service) ReadWorkFile(ctx context.Context, session identity.Session, wid string, ref WorkFileResource, use WorkFilePurpose, confirmation ...string) ([]byte, error) {
	switch use {
	case media.WorkReviewPlayback, media.WorkOriginalDownload, media.WorkExport:
	default:
		return nil, kernel.ErrInvalid
	}
	before, err := s.authorizeWorkFile(ctx, session, wid, ref, use, prepareWorkRead, filevault.FileFact{}, confirmation...)
	if err != nil {
		return nil, err
	}
	raw, err := s.assets.ReadLocalArtifact(before)
	if err != nil {
		return nil, err
	}
	if _, err = s.authorizeWorkFile(ctx, session, wid, ref, use, protectWorkRead, before, confirmation...); err != nil {
		return nil, err
	}
	return raw, nil
}

func (s *Service) authorizeWorkFile(ctx context.Context, session identity.Session, wid string, ref media.WorkFileResource, use media.WorkFilePurpose, mode workFileFundingMode, expectedReplica filevault.FileFact, confirmation ...string) (filevault.FileFact, error) {
	if s == nil || s.transactions == nil || s.creation == nil || s.billing == nil {
		return filevault.FileFact{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, ref.ProjectID, ref.TaskID, ref.WorkVersionID) {
		return filevault.FileFact{}, kernel.ErrInvalid
	}
	var replica filevault.FileFact
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		var err error
		replica, err = s.authorizeWorkFileTx(ctx, tx, wid, ref, use, mode, expectedReplica, confirmation...)
		if err != nil {
			var facts *WorkFactsConfirmation
			if errors.As(err, &facts) {
				if accessErr := s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid); accessErr != nil {
					return accessErr
				}
			}
			return err
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return filevault.FileFact{}, err
	}
	return replica, nil
}

func (s *Service) authorizeWorkFileTx(ctx context.Context, tx *sql.Tx, wid string, ref media.WorkFileResource, use media.WorkFilePurpose, mode workFileFundingMode, expectedReplica filevault.FileFact, confirmation ...string) (filevault.FileFact, error) {
	creates := creationstore.New(tx, creationstore.References{})
	if _, _, err := s.creation.LoadProject(ctx, creates, wid, ref.ProjectID, true); err != nil {
		return filevault.FileFact{}, err
	}
	axes, err := media.RequireWorkFileAxesTx(ctx, mediastore.New(tx), wid, ref, use)
	if err != nil {
		return filevault.FileFact{}, err
	}
	version, output := axes.Version, *axes.Output
	source, err := s.creation.RequestSourceForPolicyTx(ctx, creates, creation.RequestExecutionIdentity{
		WorkspaceID: wid, ProjectID: ref.ProjectID, TaskID: ref.TaskID, RequestID: version.RequestID, WorkflowType: "marketing_video",
	})
	if err != nil {
		return filevault.FileFact{}, err
	}
	if source.LicenseRegion == nil || !creation.ValidLicenseRegion(*source.LicenseRegion) {
		return filevault.FileFact{}, creation.ErrRequestRegionRequired
	}
	licenses := assetmerchant.New(tx, creationstore.Projects(tx, s.creation))
	refs := []assets.StoryboardReference{{Kind: "file", ID: ref.FileVersionID}}
	if err = assets.RequireReferenceLicenses(ctx, licenses, wid, *source.LicenseRegion, refs, s.now().UTC()); err != nil {
		return filevault.FileFact{}, err
	}
	file, err := filevaultstore.NewVersionIdentityQueries(tx).ReadyFileVersion(ctx, wid, ref.FileID, ref.FileVersionID)
	if err != nil {
		return filevault.FileFact{}, err
	}
	if file != output.File {
		return filevault.FileFact{}, kernel.ErrConflict
	}
	replica, err := filevaultstore.NewReaderStore(tx).ExactLocalReplica(ctx, file)
	if err != nil {
		return filevault.FileFact{}, err
	}
	if mode == protectWorkRead && replica != expectedReplica {
		return filevault.FileFact{}, kernel.ErrConflict
	}
	if mode != prepareWorkRead {
		if err = s.authorizeWorkFunding(ctx, tx, creates, version, output, mode == protectWorkRead); err != nil {
			return filevault.FileFact{}, err
		}
	}
	factsErr := s.requireWorkFacts(ctx, tx, wid, version, ref, use, confirmation)
	if err = assets.RequireReferenceLicenses(ctx, licenses, wid, *source.LicenseRegion, refs, s.now().UTC()); err != nil {
		return filevault.FileFact{}, err
	}
	if factsErr != nil {
		return filevault.FileFact{}, factsErr
	}
	return replica, nil
}

func (s *Service) authorizeWorkFunding(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, version media.WorkVersion, output media.WorkOutput, protect bool) error {
	wid := version.WorkspaceID
	jobs := workflowstore.New(tx)
	graph, err := jobs.ReadDAG(ctx, wid, version.GraphID)
	if err != nil {
		return err
	}
	scope := graph.Scope
	if scope.WorkspaceID != wid || scope.ProjectID != version.ProjectID || scope.RequestID != version.RequestID || scope.TaskID != version.TaskID || scope.RunID != version.RunID {
		return kernel.ErrConflict
	}
	plan, err := jobs.ReadDAGPlan(ctx, wid, graph.ID)
	if err != nil {
		return err
	}
	cycle, err := jobs.ReadDAGNodes(ctx, graph, output.Cycle)
	if err != nil {
		return err
	}
	if scope.CommandKind == workflow.TaskWaitRecoveryKind {
		return s.authorizeWaitRecoveryWorkFunding(ctx, tx, creates, graph, plan, cycle, version, output)
	}
	parents, err := workVideoParents(plan, cycle, version, output)
	if err != nil {
		return err
	}

	payments := billingstore.New(tx)
	budgetTask := version.TaskID
	repair := scope.CommandKind == "stage_start" && scope.CommandID != scope.ConfirmationID
	if repair {
		origin, found, err := creates.FindRepairTaskOrigin(ctx, wid, scope.CommandID)
		if err != nil {
			return err
		}
		if !found || origin.ProjectID != version.ProjectID || origin.RequestID != version.RequestID || origin.TaskID != version.TaskID {
			return kernel.ErrConflict
		}
		budgetTask = origin.SourceTaskID
	}
	budget, found, err := payments.ReadMarketingBudget(ctx, wid, budgetTask, false)
	if err != nil {
		return err
	}
	if !found || budget.ProjectID != version.ProjectID || budget.BaseUnitID != scope.UnitID {
		return kernel.ErrConflict
	}
	line, err := m1StageLine(budget.Lines, "video.image_to_video")
	if err != nil {
		return err
	}
	quote, err := payments.GenerationQuoteID(ctx, wid, budget.BaseUnitID)
	if err != nil {
		return err
	}
	resource := billing.DeliveryResource{WorkVersionID: version.ID, FileID: output.File.FileID, FileVersionID: output.File.VersionID, SHA256: output.File.SHA256}
	stages := make([]creationstore.PublishedStageOutput, 0, len(parents))
	if scope.CommandKind == workflow.SampleContinuationCommand {
		stages, err = continuedFilmPrefixFunding(ctx, tx, creates, graph, budget, version, len(parents))
		if err != nil {
			return err
		}
	}
	for _, node := range parents {
		stage, found, err := creates.FindStageOutput(ctx, wid, node.JobID)
		if err != nil {
			return err
		}
		if !found || stage.Kind != "video" || stage.ProjectID != version.ProjectID || stage.TaskID != version.TaskID || stage.RunID != version.RunID || stage.RequestID != version.RequestID ||
			node.Checkpoint == nil || node.Checkpoint.OutputDigest != stage.Digest || node.Checkpoint.ResultID != node.ResultID {
			return kernel.ErrConflict
		}
		pub, found, err := creates.FindStagePublication(ctx, wid, node.JobID)
		if err != nil {
			return err
		}
		if !found || pub != node.ResultID {
			return kernel.ErrConflict
		}
		stages = append(stages, creationstore.PublishedStageOutput{Output: stage, ResultID: pub})
	}
	// Match the accounting consumer's ordering when protecting several native
	// completions against the same cumulative line.
	sort.Slice(stages, func(i, j int) bool {
		a, b := stages[i].Output, stages[j].Output
		if a.CreatedAt.Equal(b.CreatedAt) {
			return a.ID < b.ID
		}
		return a.CreatedAt.Before(b.CreatedAt)
	})
	for _, published := range stages {
		stage, pub := published.Output, published.ResultID
		binding := func(_ context.Context, workspaceID string, ref billing.DeliveryResource, source billing.DeliverySource) error {
			fact := source.Fact
			if workspaceID != wid || ref != resource || source.QuoteID != quote || source.UnitID != budget.BaseUnitID || source.LineKey != line.Key ||
				fact.Kind != "complete" || fact.ProofID != pub || fact.OutputID != stage.ID || fact.OutputDigest != stage.Digest || fact.RepairScopeID != budget.ID {
				return kernel.ErrConflict
			}
			return nil
		}
		if protect && !repair {
			err = s.billing.EnsureDeliveryFundingTx(ctx, payments, wid, resource, quote, line.Key, pub, func(ctx context.Context, workspaceID, unit, key, proof string) (billing.SettlementFact, error) {
				if workspaceID != wid || unit != budget.BaseUnitID || key != line.Key || proof != pub {
					return billing.SettlementFact{}, kernel.ErrConflict
				}
				if err := requirePublishedVideoCharge(ctx, tx, stage, unit); err != nil {
					return billing.SettlementFact{}, err
				}
				return m1InitialSettlementFact(ctx, tx, stage, budget, line, proof)
			}, binding)
		} else {
			err = s.billing.RequireDeliveryFundingTx(ctx, payments, wid, resource, quote, line.Key, pub, binding)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func workVideoParents(plan workflow.DAGPlan, cycle []workflow.DAGNodeFact, version media.WorkVersion, output media.WorkOutput) ([]workflow.DAGNodeFact, error) {
	kinds := make(map[string]string, len(plan.Nodes))
	facts := make(map[string]workflow.DAGNodeFact, len(cycle))
	var compose workflow.DAGNodeSpec
	for _, node := range plan.Nodes {
		kinds[node.Key] = node.Kind
		if node.Key == version.NodeKey {
			compose = node
		}
	}
	for _, node := range cycle {
		facts[node.Key] = node
	}
	node := facts[version.NodeKey]
	if !workflow.IsCompositionJobKind(compose.Kind) || len(compose.Parents) == 0 || node.JobState != "succeeded" || node.JobID != output.JobID || node.ResultID != output.ResultID ||
		node.Checkpoint == nil || node.Checkpoint.ResultID != output.ResultID || node.Checkpoint.OutputDigest != output.File.SHA256 {
		return nil, kernel.ErrConflict
	}
	parents := make([]workflow.DAGNodeFact, 0, len(compose.Parents))
	videoKind := "video"
	if compose.Kind == workflow.TaskWaitRecoveryCompose {
		videoKind = workflow.TaskWaitRecoveryVideo
	}
	for _, key := range compose.Parents {
		parent := facts[key]
		if kinds[key] != videoKind || parent.JobState != "succeeded" {
			return nil, kernel.ErrConflict
		}
		parents = append(parents, parent)
	}
	return parents, nil
}

func (s *Service) authorizeWaitRecoveryWorkFunding(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, graph workflow.DAG, plan workflow.DAGPlan, cycle []workflow.DAGNodeFact, version media.WorkVersion, output media.WorkOutput) error {
	if version.NodeKind != workflow.TaskWaitRecoveryCompose {
		return kernel.ErrConflict
	}
	if _, err := workVideoParents(plan, cycle, version, output); err != nil {
		return err
	}
	wid := version.WorkspaceID
	jobs := workflowstore.New(tx)
	payments := billingstore.New(tx)
	budget, found, err := payments.ReadMarketingBudget(ctx, wid, version.TaskID, false)
	if err != nil {
		return err
	}
	if !found {
		return kernel.ErrConflict
	}
	command, err := jobs.ReadTaskWaitRecoveryCommand(ctx, wid, graph.Scope.RunID, graph.RootJobID)
	if err != nil {
		return err
	}
	funding, err := readM1WaitRecoveryFunding(ctx, payments, budget, command)
	if err != nil {
		return err
	}
	if graph.Scope.UnitID != funding.UnitID || !funding.Terms.IsProduction() {
		return kernel.ErrConflict
	}
	lineage, err := jobs.ReadTaskWaitRecoveryLineage(ctx, command, funding.Terms)
	if err != nil {
		return err
	}
	release, err := jobs.ReadTaskWaitRecoveryStoryboard(ctx, command, funding.Terms)
	if err != nil {
		return err
	}
	doc, err := m1FrozenDocument(release.Snapshot)
	if err != nil {
		return err
	}
	original, err := m1StageLine(budget.Lines, "video.image_to_video")
	if err != nil {
		return err
	}
	originalQuote, err := payments.GenerationQuoteID(ctx, wid, budget.BaseUnitID)
	if err != nil {
		return err
	}
	resource := billing.DeliveryResource{WorkVersionID: version.ID, FileID: output.File.FileID, FileVersionID: output.File.VersionID, SHA256: output.File.SHA256}
	origin := lineage[len(lineage)-1].Terms
	var prefix []creationstore.PublishedStageOutput
	if sample := recoveredSampleProduction(lineage); sample != nil {
		if version.ProductionRange != continuedFilmRange(graph.Scope.Production) {
			return kernel.ErrConflict
		}
		proof, err := readWaitRecoverySampleProof(ctx, tx, sample, doc, budget)
		if err != nil {
			return err
		}
		prefix, err = samplePrefixOutputs(ctx, tx, creates, version, proof, len(doc.Content.Shots)-len(proof.shots))
		if err != nil {
			return err
		}
	}
	for n, shot := range doc.Content.Shots {
		var published creationstore.PublishedStageOutput
		if n < len(prefix) {
			published = prefix[n]
		} else {
			published, err = waitRecoveryStageOutput(ctx, creates, graph.Scope, lineage, cycle, m1NodeKey("video", n), shot.ID, "video")
			if err != nil {
				return err
			}
		}
		unit, quote, line := budget.BaseUnitID, originalQuote, original.Key
		stage := published.Output
		if stage.RunID == graph.Scope.RunID {
			unit, quote, line = funding.UnitID, funding.QuoteID, funding.Line.Key
		} else if n >= len(prefix) && (stage.RunID != origin.Source.RunID || origin.Storyboard != nil && origin.Source.CommandKind != workflow.SampleContinuationCommand) {
			priorFunding, err := m1PublishedRecoveryFunding(ctx, tx, budget, stage, published.ResultID)
			if err != nil {
				return err
			}
			unit, quote, line = priorFunding.UnitID, priorFunding.QuoteID, priorFunding.Line.Key
		}
		if err := s.billing.RequireDeliveryFundingTx(ctx, payments, wid, resource, quote, line, published.ResultID,
			func(_ context.Context, workspaceID string, ref billing.DeliveryResource, source billing.DeliverySource) error {
				fact := source.Fact
				if workspaceID != wid || ref != resource || source.UnitID != unit || source.QuoteID != quote || source.LineKey != line ||
					fact.Kind != "complete" || fact.ProofID != published.ResultID || fact.OutputID != stage.ID || fact.OutputDigest != stage.Digest || fact.RepairScopeID != budget.ID {
					return kernel.ErrConflict
				}
				return nil
			}); err != nil {
			return err
		}
	}
	return nil
}
