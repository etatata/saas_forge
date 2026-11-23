package application

import (
	"context"
	"database/sql"
	"strconv"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type MarketingRepairExecution struct {
	Receipt ops.PlatformRepairReceipt
	Run     workflow.Run
}

func (s *MarketingRepairs) StartWithNative(ctx context.Context, session identity.Session, in ops.PlatformRepairInput, plan M1RepairNativePlan) (MarketingRepairExecution, error) {
	return s.start(ctx, session, in, func(ctx context.Context, tx *sql.Tx, execution MarketingRepairExecution) error {
		return s.authorizeNative(ctx, tx, execution, plan)
	})
}

// Start revalidates the normal fresh administrator and every original source
// gate in the same transaction that establishes the covered production scope.
// It grants no supplier calls; the worker still needs separate native authority.
func (s *MarketingRepairs) Start(ctx context.Context, session identity.Session, in ops.PlatformRepairInput) (MarketingRepairExecution, error) {
	return s.start(ctx, session, in, nil)
}

func (s *MarketingRepairs) start(ctx context.Context, session identity.Session, in ops.PlatformRepairInput, after func(context.Context, *sql.Tx, MarketingRepairExecution) error) (MarketingRepairExecution, error) {
	var out MarketingRepairExecution
	receipt, e := s.prepare(ctx, session, in, func(ctx context.Context, tx *sql.Tx, receipt ops.PlatformRepairReceipt) error {
		creates := creationstore.New(tx, creationstore.References{})
		source, e := creates.ReadTaskOutcome(ctx, in.WorkspaceID, receipt.Request.Source.TaskID)
		if e != nil {
			return e
		}
		scope, found, e := creates.FindExecutionScope(ctx, in.WorkspaceID, source.ScopeID)
		if e != nil {
			return e
		}
		if !found || scope.Phase != "production" {
			return kernel.ErrConflict
		}
		jobs := workflowstore.New(tx)
		facts, e := jobs.ReadExecutionRoot(ctx, in.WorkspaceID, scope.RootJobID)
		if e != nil {
			return e
		}
		original := facts.Run
		command, e := jobs.ReadExecutionCommand(ctx, workflow.LeasedJob{WorkspaceID: in.WorkspaceID, VideoTaskID: source.TaskID, RunID: scope.RunID, JobID: scope.RootJobID, RequestID: source.RequestID, Kind: scope.CommandKind, WorkflowType: "marketing_video"})
		if e != nil {
			return e
		}
		doc, e := m1FrozenDocument(command.Storyboard)
		if e != nil {
			return e
		}
		if doc.Digest != receipt.Request.Source.DocumentDigest {
			return kernel.ErrConflict
		}
		child, found, e := creates.FindRepairTaskOrigin(ctx, in.WorkspaceID, receipt.Request.ID)
		if e != nil {
			return e
		}
		if !found || child.TaskID != receipt.Effect.TaskID || child.RequestID != receipt.Effect.RequestID {
			return kernel.ErrConflict
		}
		revision, e := strconv.ParseInt(child.ProjectRevision, 10, 64)
		if e != nil {
			return kernel.ErrConflict
		}
		at, e := jobs.DBNow(ctx)
		if e != nil {
			return e
		}
		input, e := s.projects.creation.RequestSourceForPolicyTx(ctx, creates, creation.RequestExecutionIdentity{WorkspaceID: in.WorkspaceID, ProjectID: receipt.Request.Source.ProjectID, TaskID: source.TaskID, RequestID: source.RequestID, WorkflowType: "marketing_video"})
		if e != nil {
			return e
		}
		rule := creation.ShotCompilerV1
		if input.ProductionProfile != nil {
			rule = input.ProductionProfile.CompilerRule
		}
		if doc.Content.SchemaVersion == 2 && doc.Content.NativeVideoPlan != nil {
			rule = doc.Content.NativeVideoPlan.RuleVersion
		}
		if _, e = creation.CompileProductionProfile(rule, input.ProductionProfile); e != nil {
			return e
		}
		c, e := workflow.StartPlatformRepairRunTx(ctx, jobs, workflow.PlatformRepairCommand{ID: receipt.Request.ID, SourceRunID: scope.RunID, SourceRootJobID: scope.RootJobID, SourceDocumentDigest: doc.Digest, CompilerRule: rule, Snapshot: command.Storyboard, Run: workflow.Run{RunInput: workflow.RunInput{WorkspaceID: in.WorkspaceID, ProjectID: receipt.Request.Source.ProjectID, VideoTaskID: child.TaskID, RequestID: child.RequestID, ConfirmationID: original.ConfirmationID, UnitID: original.UnitID, WorkflowType: "marketing_video", Stage: "repair", ProjectRevision: revision}}}, at)
		if e != nil {
			return e
		}
		if e = registerTaskExecutionTx(ctx, tx, in.WorkspaceID, c.Run.JobID, "production"); e != nil {
			return e
		}
		out.Run = c.Run
		out.Receipt = receipt
		if after != nil {
			return after(ctx, tx, out)
		}
		return nil
	})
	if e != nil {
		return MarketingRepairExecution{}, e
	}
	out.Receipt = receipt
	return out, nil
}
