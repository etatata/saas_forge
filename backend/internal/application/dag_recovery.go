package application

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type DAGRecoveryInput struct {
	GraphID, ActionID string
	SourceCycle       int64
}

// DAGReuseCheck is supplied by a server-registered executor and must only read
// the original checkpoint/artifact facts in this transaction. It is not a
// client option, a default "true", or permission to regenerate missing output.
type DAGReuseCheck func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error)

// DAGRecovery coordinates recovery in the authorization transaction supplied by its caller.
type DAGRecovery struct {
	creation   *creation.Service
	assets     *assets.Service
	references creationstore.ReferenceQueries
	now        kernel.Clock
}

func NewDAGRecovery(create *creation.Service, asset *assets.Service, refs creationstore.ReferenceQueries, now kernel.Clock) *DAGRecovery {
	if now == nil {
		now = time.Now
	}
	return &DAGRecovery{creation: create, assets: asset, references: refs, now: now}
}

func (s *DAGRecovery) requireProjectLicenses(ctx context.Context, tx *sql.Tx, wid, project string) error {
	return s.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, s.creation)), wid, project, s.now().UTC())
}

func (s *DAGRecovery) RecoverMerchant(ctx context.Context, transactions WorkspaceTransactions, session identity.Session, wid string, in DAGRecoveryInput, reuse DAGReuseCheck) (workflow.DAGRecoveryReceipt, error) {
	if s == nil || transactions == nil || s.creation == nil || s.assets == nil || reuse == nil {
		return workflow.DAGRecoveryReceipt{}, identity.ErrInvalid
	}
	access := dagRecoveryAccess{
		actor: session.UserID,
		revalidate: func(ctx context.Context, tx *sql.Tx, _ workflow.DAGScope) error {
			return transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
		},
		finalize: func(ctx context.Context, tx *sql.Tx) error {
			_, role, err := workspace.NameAndRole(ctx, workspacestore.New(tx), session.UserID, wid, false)
			if err != nil {
				return err
			}
			if role != "owner" && role != "admin" {
				return identity.ErrForbidden
			}
			return nil
		},
	}
	var out workflow.DAGRecoveryReceipt
	err := transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		var err error
		out, err = s.recoverDAGTx(ctx, tx, wid, in, access, reuse)
		return err
	})
	if err != nil {
		return workflow.DAGRecoveryReceipt{}, err
	}
	return out, nil
}

type dagRecoveryAccess struct {
	actor        string
	finalize     func(context.Context, *sql.Tx) error
	revalidate   func(context.Context, *sql.Tx, workflow.DAGScope) error
	authorizeNew func(context.Context, *sql.Tx, workflow.DAGScope, []workflow.DAGNodeSpec) error
	audit        func(context.Context, *sql.Tx, workflow.DAGRecoveryReceipt) error
}

func (s *DAGRecovery) recoverDAGTx(ctx context.Context, tx *sql.Tx, wid string, in DAGRecoveryInput, access dagRecoveryAccess, reuse DAGReuseCheck) (workflow.DAGRecoveryReceipt, error) {
	var recheckScope workflow.DAGScope
	var continuation *workflow.SampleContinuation
	var deadline time.Time
	var currentSource, created bool
	create := creationstore.New(tx, s.references.Bind(tx))
	checks := workflow.DAGRecoveryChecks{
		Authorize: func(ctx context.Context, scope workflow.DAGScope) error {
			recheckScope = scope
			if err := access.revalidate(ctx, tx, scope); err != nil {
				return err
			}

			if scope.WorkspaceID != wid {
				return identity.ErrNotFound
			}
			_, revision, err := s.creation.LoadProject(ctx, create, wid, scope.ProjectID, true)
			if err != nil {
				return err
			}
			if revision != scope.ProjectRevision {
				return identity.ErrConflict
			}
			if _, err := s.creation.RequireTaskExecutionRecoveryTx(ctx, create, wid, scope.ProjectID, scope.TaskID); err != nil {
				return err
			}
			current, err := create.ReadTaskOutcome(ctx, wid, scope.TaskID)
			if err != nil {
				return err
			}
			jobs := workflowstore.New(tx)
			graph, err := jobs.ReadDAG(ctx, wid, in.GraphID)
			if err != nil {
				return err
			}
			root, sourceCycle := graph.RootJobID, in.SourceCycle
			if scope.CommandKind == workflow.SampleContinuationCommand {
				command, err := jobs.ReadExecutionCommand(ctx, workflow.LeasedJob{WorkspaceID: wid, RunID: scope.RunID, VideoTaskID: scope.TaskID,
					RequestID: scope.RequestID, JobID: graph.RootJobID, Kind: workflow.SampleContinuationCommand})
				if err != nil {
					return err
				}
				c := command.SampleContinuation
				if c == nil || c.ID != graph.Scope.ContinuationID || command.GraphID != graph.ID {
					return identity.ErrConflict
				}
				original, err := jobs.ReadDAG(ctx, wid, c.Source.SampleGraphID)
				if err != nil {
					return err
				}
				if original.Scope.CommandID != c.Source.ReleaseID || original.Scope.RunID != scope.RunID || original.CurrentCycle != c.Source.SampleCycle {
					return identity.ErrConflict
				}
				continuation = c
				root, sourceCycle = original.RootJobID, c.TaskCycle(sourceCycle)
			}
			if current.ScopeID != root {
				return identity.ErrConflict
			}
			if current.Cycle == sourceCycle {
				currentSource = true
				deadline, err = create.CurrentTaskWaitDeadline(ctx, wid, scope.TaskID, creation.WaitForRecovery)
				if err != nil {
					return err
				}
				if err := requireTaskWaitUnexpired(ctx, create, deadline); err != nil {
					return err
				}
			}
			switch scope.CommandKind {
			case "stage_start":
				intent, err := s.creation.RequireRecoveryConfirmationTx(ctx, create, wid, scope.ProjectID, scope.ConfirmationID)
				if err != nil {
					return err
				}
				if intent.VideoTaskID != scope.TaskID {
					return identity.ErrConflict
				}
				if _, err = requestPolicySourceTx(ctx, tx, s.creation, s.now, creation.RequestExecutionIdentity{WorkspaceID: wid, ProjectID: scope.ProjectID, TaskID: intent.VideoTaskID, RequestID: intent.RequestID, WorkflowType: intent.WorkflowType}, true); err != nil {
					return err
				}
			case "storyboard_production", workflow.SampleContinuationCommand:
				doc, _, err := projectDocumentState(ctx, tx, s.creation, s.references, s.now, wid, scope.ProjectID, StoryboardProductionInput{VideoTaskID: scope.TaskID, ExpectedRevision: scope.CommandRevision, ExpectedProjectRevision: strconv.FormatInt(scope.ProjectRevision, 10)}, true, true)
				if err != nil {
					return err
				}
				if doc.Digest != scope.CommandDigest {
					return identity.ErrConflict
				}

			default:
				return identity.ErrConflict
			}
			if err := workspace.RequireUnrestricted(ctx, workspacestore.New(tx), wid); err != nil {
				return err
			}
			if err := s.requireProjectLicenses(ctx, tx, wid, scope.ProjectID); err != nil {
				return err
			}
			if access.finalize != nil {
				return access.finalize(ctx, tx)
			}
			return nil
		},
		AuthorizeNew: func(ctx context.Context, nodes []workflow.DAGNodeSpec) error {
			created = true
			if access.authorizeNew != nil {
				if !currentSource || deadline.IsZero() {
					return identity.ErrConflict
				}
				if err := access.authorizeNew(ctx, tx, recheckScope, nodes); err != nil {
					return err
				}
			}
			if continuation == nil {
				return nil
			}
			closed, err := create.CurrentTaskControlClosed(ctx, wid, continuation.Source.TaskID)
			if err != nil {
				return err
			}
			if closed {
				return identity.ErrConflict
			}
			var videos []string
			for _, node := range nodes {
				if node.Kind == "video" {
					videos = append(videos, node.Key)
				}
			}
			if len(videos) == 0 {
				return nil
			}
			if err := requireSampleContinuationVideoFunding(ctx, billingstore.New(tx), continuation.Source); err != nil {
				return err
			}
			return requireReplaceableSampleJobs(ctx, tx, wid, workflow.TaskWaitRecoverySource{GraphID: in.GraphID, RunID: recheckScope.RunID, Cycle: in.SourceCycle}, videos)
		},
		Reusable: func(ctx context.Context, c workflow.DAGReuseCandidate) (bool, error) { return reuse(ctx, tx, c) },
	}
	out, err := workflow.RecoverDAGTx(ctx, workflowstore.New(tx), workflow.DAGRecoveryRequest{WorkspaceID: wid, GraphID: in.GraphID, ActionID: in.ActionID, ActorID: access.actor, SourceCycle: in.SourceCycle}, checks)
	if err != nil {
		return workflow.DAGRecoveryReceipt{}, err
	}
	if err := checks.Authorize(ctx, recheckScope); err != nil {
		return workflow.DAGRecoveryReceipt{}, err
	}
	if created && access.audit != nil {
		if err := access.audit(ctx, tx, out); err != nil {
			return workflow.DAGRecoveryReceipt{}, err
		}
	}
	if _, err = reconcileTaskOutcomeWithPreviewTx(ctx, tx, s.creation, wid, recheckScope.TaskID, TaskOutcomeTrigger{}, true, "", 0); err != nil {
		return workflow.DAGRecoveryReceipt{}, err
	}
	if err := requireTaskWaitUnexpired(ctx, create, deadline); err != nil {
		return workflow.DAGRecoveryReceipt{}, err
	}
	return out, nil
}
