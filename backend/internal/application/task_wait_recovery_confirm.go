package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

var taskWaitRecoveryQuoteID = regexp.MustCompile(`^wait-recovery-[a-f0-9]{64}$`)

// ConfirmTaskWaitRecoveryQuote consumes a single reviewed remainder and returns
// its dedicated command. It is independent of the ordinary quote endpoint.
func (s *Service) ConfirmTaskWaitRecoveryQuote(ctx context.Context, session identity.Session, wid, project, task, quoteID, key string) (workflow.TaskWaitRecoveryReceipt, error) {
	var receipt workflow.TaskWaitRecoveryReceipt
	if s == nil || s.transactions == nil || s.creation == nil || s.billing == nil || s.assets == nil {
		return receipt, creation.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, project, task) || !productionKey(key) || !taskWaitRecoveryQuoteID.MatchString(quoteID) {
		return receipt, kernel.ErrInvalid
	}
	digest := m1Digest(key)
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		_, revision, err := s.creation.LoadProject(ctx, creates, wid, project, true)
		if err != nil {
			return err
		}
		payments := billingstore.New(tx)
		jobs := workflowstore.New(tx)
		if previous, found, err := jobs.FindTaskWaitRecoveryAction(ctx, wid, session.UserID, digest); err != nil {
			return err
		} else if found {
			if previous.ProjectID != project || previous.TaskID != task {
				return kernel.ErrConflict
			}
			previousQuote, err := payments.GenerationQuoteID(ctx, wid, previous.UnitID)
			if err != nil {
				return err
			}
			if previousQuote != quoteID {
				return kernel.ErrConflict
			}
			if err := s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid); err != nil {
				return err
			}
			receipt = previous
			return nil
		}
		if err := requireWorkspaceConfirmationRole(ctx, tx, session.UserID, wid); err != nil {
			return err
		}
		binding, err := s.billing.QuoteContextTx(ctx, payments, wid, quoteID)
		if err != nil {
			return err
		}
		var frozen taskWaitRecoveryQuoteScope
		if json.Unmarshal(binding.Scope, &frozen) != nil || frozen.Kind != billing.TaskWaitRecoveryQuoteKind ||
			frozen.VideoTaskID != task || binding.ProjectRef != project || !resourceIDForOutcome(frozen.ExpiryEventID, binding.ConfirmationID) {
			return kernel.ErrConflict
		}
		if binding.ProjectRevision != revision {
			return kernel.ErrConflict
		}
		current, err := creates.ReadTaskOutcome(ctx, wid, task)
		if err != nil {
			return err
		}
		if current.ProjectID != project {
			return kernel.ErrNotFound
		}
		require := s.creation.RequireTaskWaitRecoveryConfirmationTx
		if frozen.ReleasedPreviewRevision != 0 && current.Status == "awaiting_confirmation" {
			require = s.creation.RequireReleasedPreviewProductionConfirmationTx
		}
		intent, err := require(ctx, creates, wid, project, binding.ConfirmationID)
		if err != nil {
			return err
		}
		if intent.VideoTaskID != task {
			return kernel.ErrConflict
		}
		if _, err := s.confirmationGatesTx(ctx, tx, session, wid, project, intent); err != nil {
			return err
		}
		terms, line, expired, deadline, err := s.authorizedTaskWaitRecoveryTermsTx(ctx, tx, current, frozen.ExpiryEventID, revision)
		if err != nil {
			return err
		}
		scope, err := json.Marshal(terms)
		if err != nil {
			return err
		}
		expected, err := billing.CalculateQuote([]billing.QuoteLineSpec{line})
		if err != nil {
			return err
		}
		currentLines, err := json.Marshal(expected.Lines)
		if err != nil {
			return err
		}
		frozenLines, err := json.Marshal(binding.Lines)
		if err != nil {
			return err
		}
		if m1SpecDigest(scope) != m1SpecDigest(binding.Scope) || m1SpecDigest(currentLines) != m1SpecDigest(frozenLines) {
			return kernel.ErrConflict
		}
		if err := s.requireTaskWaitRecoverySources(ctx, tx, wid, project, intent, frozen.TaskWaitRecoveryTerms); err != nil {
			return err
		}
		unit, err := s.billing.ConfirmTaskWaitRecoveryQuoteTx(ctx, payments, wid, quoteID, intent.ConfirmationID, s.now, memberFeeConfirmation(tx, session.UserID, wid))
		if err != nil {
			return err
		}
		run, err := workflow.StartRunTx(ctx, jobs, workflow.RunInput{RequestID: intent.RequestID, WorkspaceID: wid, ProjectID: project,
			VideoTaskID: task, ConfirmationID: intent.ConfirmationID, UnitID: unit, WorkflowType: intent.WorkflowType, Stage: workflow.TaskWaitRecoveryKind, ProjectRevision: revision}, s.now())
		if err != nil {
			return err
		}
		receipt = workflow.TaskWaitRecoveryReceipt{WorkspaceID: wid, ProjectID: project, TaskID: task, ExpiryEventID: expired.EventID,
			UnitID: unit, ConfirmationID: intent.ConfirmationID, RunID: run.ID, RootJobID: run.JobID, ActorID: session.UserID, ActionDigest: digest, CreatedAt: run.CreatedAt}
		if err := jobs.InsertTaskWaitRecoveryCommand(ctx, receipt); err != nil {
			return err
		}
		original, found, err := creates.FindExecutionScope(ctx, wid, expired.ScopeID)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrConflict
		}
		phase := original.Phase
		if terms.Storyboard != nil {
			phase = "production"
		}
		scopeFact := creation.ExecutionScope{WorkspaceID: wid, TaskID: task,
			ProjectID: project, RequestID: run.RequestID, RunID: run.ID, RootJobID: run.JobID,
			CommandKind: workflow.TaskWaitRecoveryKind, CommandID: expired.EventID, Phase: phase}
		if terms.ReleasedPreviewRevision != 0 && current.Status == "awaiting_confirmation" {
			_, err = creation.RegisterReleasedPreviewProductionTx(ctx, creates, scopeFact, current)
		} else {
			_, err = creation.RegisterTaskWaitRecoveryExecutionTx(ctx, creates, scopeFact, expired)
		}
		if err != nil {
			return err
		}
		if err := s.creation.RecordQueuedConfirmationTx(ctx, creates, wid, creation.QueuedConfirmation{ProjectID: project, TaskID: task,
			ConfirmationID: intent.ConfirmationID, UnitID: unit, RunID: run.ID, ActorID: session.UserID}); err != nil {
			return err
		}
		if _, err := s.confirmationGatesTx(ctx, tx, session, wid, project, intent); err != nil {
			return err
		}
		if err := requireTaskWaitUnexpired(ctx, creates, deadline); err != nil {
			return err
		}
		return s.requireTaskWaitRecoverySources(ctx, tx, wid, project, intent, frozen.TaskWaitRecoveryTerms)
	})
	if err != nil {
		return workflow.TaskWaitRecoveryReceipt{}, err
	}
	return receipt, nil
}

func (s *Service) requireTaskWaitRecoverySources(ctx context.Context, tx *sql.Tx, wid, project string, intent creation.StageIntent, terms workflow.TaskWaitRecoveryTerms) error {
	source := terms.Source
	sources := []workflow.TaskWaitRecoverySource{source}
	jobs := workflowstore.New(tx)
	var release workflow.StoryboardProduction
	sample := terms.Storyboard
	if source.CommandKind == "storyboard_production" || source.CommandKind == workflow.SampleContinuationCommand {
		releaseID := source.CommandID
		if source.CommandKind == workflow.SampleContinuationCommand {
			if sample == nil || sample.Sample == nil {
				return kernel.ErrConflict
			}
			releaseID = sample.Sample.ReleaseID
		}
		var found bool
		var err error
		release, found, err = jobs.FindStoryboardProduction(ctx, wid, intent.VideoTaskID, source.CommandRevision)
		if err != nil {
			return err
		}
		if !found || release.ID != releaseID || release.RunID != source.RunID || release.Digest != source.CommandDigest {
			return kernel.ErrConflict
		}
	} else if source.CommandKind == workflow.TaskWaitRecoveryKind {
		previous, err := jobs.ReadTaskWaitRecoveryCommand(ctx, wid, source.RunID, source.RootJobID)
		if err != nil {
			return err
		}
		if previous.TaskID != intent.VideoTaskID || previous.ProjectID != project || previous.ExpiryEventID != source.CommandID {
			return kernel.ErrConflict
		}
		prior, err := previous.Terms()
		if err != nil {
			return err
		}
		lineage, err := jobs.ReadTaskWaitRecoveryLineage(ctx, previous, prior)
		if err != nil {
			return err
		}
		for _, link := range lineage {
			sources = append(sources, link.Terms.Source)
		}
		if terms.Continuation == "production" {
			origin := lineage[len(lineage)-1]
			sample = recoveredSampleProduction(lineage)
			release, err = jobs.ReadTaskWaitRecoveryStoryboard(ctx, origin.Command, origin.Terms)
			if err != nil {
				return err
			}
		}
	}
	if len(release.Snapshot) != 0 {
		doc, err := m1FrozenDocument(release.Snapshot)
		if err != nil {
			return err
		}
		request, err := s.creation.RequestSourceForPolicyTx(ctx, creationstore.New(tx, creationstore.References{}), creation.RequestExecutionIdentity{
			WorkspaceID: wid, ProjectID: project, TaskID: intent.VideoTaskID, RequestID: intent.RequestID, WorkflowType: intent.WorkflowType})
		if err != nil {
			return err
		}
		if err := requireFrozenStoryboardLicenses(ctx, tx, s.creation, wid, request, doc, s.now().UTC()); err != nil {
			return err
		}
	}
	if sample != nil && sample.Sample != nil {
		if _, err := s.authorizeWorkFileTx(ctx, tx, wid, sampleWorkRef(*sample.Sample), WorkReviewPlayback, checkWorkFunding, filevault.FileFact{}); err != nil {
			return err
		}
	}
	creates := creationstore.New(tx, creationstore.References{})
	files := filevaultstore.NewVersionIdentityQueries(tx)
	for _, source := range sources {
		if sample != nil && sample.Sample != nil && source.GraphID == sample.Sample.SampleGraphID {
			continue
		}
		if err := requireTaskWaitCheckpointFiles(ctx, creates, files, wid, intent.VideoTaskID, source); err != nil {
			return err
		}
	}
	return nil
}

func requireTaskWaitCheckpointFiles(ctx context.Context, creates *creationstore.Store, files filevault.VersionIdentityQueries, wid, task string, source workflow.TaskWaitRecoverySource) error {
	for _, node := range source.Nodes {
		if node.Checkpoint == nil {
			continue
		}
		output, found, err := creates.FindPublishedStageOutput(ctx, wid, node.ResultID)
		if err != nil {
			return err
		}
		if !found || output.JobID != node.JobID || output.TaskID != task || output.RunID != source.RunID ||
			output.Digest != node.Checkpoint.OutputDigest || (output.Kind != "video" && output.Kind != "keyframe") {
			return kernel.ErrConflict
		}
		file, err := files.ReadyFileVersion(ctx, wid, output.FileID, output.FileVersionID)
		if err != nil {
			return err
		}
		if file.SHA256 != output.Digest || file.ByteSize != output.ByteSize {
			return kernel.ErrConflict
		}
	}
	return nil
}
