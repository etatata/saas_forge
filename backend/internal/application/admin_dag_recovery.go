package application

import (
	"context"
	"database/sql"
	"errors"
	"time"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type DAGRecoveryTarget struct{ WorkspaceID, ProjectID, TaskID string }

type AdminDAGRecoveryTransactions interface {
	WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
	RevalidateAdminTx(context.Context, *sql.Tx, identity.Session, string) error
}

type AdminDAGRecovery struct {
	transactions   AdminDAGRecoveryTransactions
	recovery       *DAGRecovery
	readPermission string
}

type DAGRecoveryOffer struct {
	GraphID     string    `json:"graphId"`
	SourceCycle int64     `json:"sourceCycle,string"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

func NewAdminDAGRecovery(tx AdminDAGRecoveryTransactions, recovery *DAGRecovery, readPermission string) *AdminDAGRecovery {
	return &AdminDAGRecovery{transactions: tx, recovery: recovery, readPermission: readPermission}
}

func (s *AdminDAGRecovery) Read(ctx context.Context, session identity.Session, target DAGRecoveryTarget) (*DAGRecoveryOffer, error) {
	if !resourceIDForOutcome(target.WorkspaceID, target.ProjectID, target.TaskID) {
		return nil, kernel.ErrInvalid
	}
	var offer *DAGRecoveryOffer
	err := s.transactions.WithAdminTx(ctx, session, identity.PermissionMerchantManage, func(tx *sql.Tx, _ string) error {
		if err := s.transactions.RevalidateAdminTx(ctx, tx, session, s.readPermission); err != nil {
			return err
		}
		wid := target.WorkspaceID
		creates := creationstore.New(tx, creationstore.References{})
		task, found, err := creates.ReadTask(ctx, wid, target.TaskID)
		if err != nil {
			return err
		}
		if !found || task.ProjectRef != target.ProjectID {
			return kernel.ErrNotFound
		}
		if task.CoveredRepair || task.Status != "failed" {
			return nil
		}
		current, err := creates.ReadTaskOutcome(ctx, wid, target.TaskID)
		if err != nil || current.ScopeID == "" {
			return err
		}
		deadline, err := creates.CurrentTaskWaitDeadline(ctx, wid, target.TaskID, creation.WaitForRecovery)
		if err != nil || deadline.IsZero() {
			return err
		}
		if err := requireTaskWaitUnexpired(ctx, creates, deadline); err != nil {
			if errors.Is(err, kernel.ErrConflict) {
				return nil
			}
			return err
		}
		result, err := workflowstore.New(tx).ReadExecutionOutcome(ctx, wid, current.ScopeID)
		if err != nil {
			return err
		}
		if result.Graph != nil && result.Graph.Scope.ProjectID == target.ProjectID && result.Graph.Scope.TaskID == target.TaskID &&
			adminRecoverableCommand(result.Graph.Scope.CommandKind) && result.TaskCycle() == current.Cycle && result.Evaluation.Status == "failed" {
			offer = &DAGRecoveryOffer{GraphID: result.Graph.ID, SourceCycle: result.Graph.CurrentCycle, ExpiresAt: deadline}
		}
		return nil
	})
	return offer, err
}

func (s *AdminDAGRecovery) Recover(ctx context.Context, session identity.Session, target DAGRecoveryTarget, in DAGRecoveryInput) (workflow.DAGRecoveryReceipt, error) {
	if !resourceIDForOutcome(target.WorkspaceID, target.ProjectID, target.TaskID, in.GraphID, in.ActionID) || in.SourceCycle < 1 {
		return workflow.DAGRecoveryReceipt{}, kernel.ErrInvalid
	}
	var receipt workflow.DAGRecoveryReceipt
	err := s.transactions.WithAdminTx(ctx, session, identity.PermissionMerchantManage, func(tx *sql.Tx, actor string) error {
		checkPermission := func(ctx context.Context, tx *sql.Tx) error {
			if err := s.transactions.RevalidateAdminTx(ctx, tx, session, identity.PermissionMerchantManage); err != nil {
				return err
			}
			return s.transactions.RevalidateAdminTx(ctx, tx, session, s.readPermission)
		}
		if err := checkPermission(ctx, tx); err != nil {
			return err
		}
		// Acquire the workspace restriction gate before the project, as worker
		// preflight and merchant confirmation do.
		if err := workspace.RequireUnrestricted(ctx, workspacestore.New(tx), target.WorkspaceID); err != nil {
			return err
		}
		verifyScope := func(scope workflow.DAGScope) error {
			if scope.ProjectID != target.ProjectID || scope.TaskID != target.TaskID {
				return kernel.ErrNotFound
			}
			if !adminRecoverableCommand(scope.CommandKind) {
				return kernel.ErrConflict
			}
			return nil
		}
		wid := target.WorkspaceID
		if _, err := creationstore.New(tx, creationstore.References{}).LockProject(ctx, wid, target.ProjectID); err != nil {
			return err
		}
		jobs := workflowstore.New(tx)
		graph, err := jobs.ReadDAG(ctx, wid, in.GraphID)
		if err != nil {
			return err
		}
		if err := verifyScope(graph.Scope); err != nil {
			return err
		}
		key := workflow.DAGRecoveryRequest{WorkspaceID: wid, GraphID: in.GraphID, ActionID: in.ActionID, ActorID: actor, SourceCycle: in.SourceCycle}
		old, found, err := jobs.FindDAGRecovery(ctx, key)
		if err != nil {
			return err
		}
		if found {
			if old.DAGRecoveryRequest != key {
				return kernel.ErrConflict
			}
			if err := checkPermission(ctx, tx); err != nil {
				return err
			}
			// Reading the committed receipt remains possible after the task
			// advances. Its current eligibility only gates a new cycle.
			receipt = old
			return s.recovery.requireProjectLicenses(ctx, tx, wid, target.ProjectID)
		}
		access := dagRecoveryAccess{
			actor: actor,
			revalidate: func(ctx context.Context, tx *sql.Tx, scope workflow.DAGScope) error {
				if err := verifyScope(scope); err != nil {
					return err
				}
				return checkPermission(ctx, tx)
			},
			authorizeNew: func(ctx context.Context, tx *sql.Tx, scope workflow.DAGScope, nodes []workflow.DAGNodeSpec) error {
				return authorizeAdminRecoveryNodes(ctx, tx, scope, in, nodes)
			},
			audit: func(ctx context.Context, tx *sql.Tx, receipt workflow.DAGRecoveryReceipt) error {
				return identityinfra.AdminAudit(ctx, tx, actor, target.TaskID, "video_task.dag_recovery", map[string]any{
					"workspaceId": target.WorkspaceID, "projectId": target.ProjectID, "graphId": receipt.GraphID,
					"actionId": receipt.ActionID, "sourceCycle": receipt.SourceCycle, "targetCycle": receipt.TargetCycle,
				})
			},
		}
		receipt, err = s.recovery.recoverDAGTx(ctx, tx, wid, in, access, reuseAdminStageOutput)
		return err
	})
	if err != nil {
		return workflow.DAGRecoveryReceipt{}, err
	}
	return receipt, nil
}

func adminRecoverableCommand(kind string) bool {
	return kind == "stage_start" || kind == "storyboard_production" || kind == workflow.SampleContinuationCommand
}

func reuseAdminStageOutput(ctx context.Context, tx *sql.Tx, candidate workflow.DAGReuseCandidate) (bool, error) {
	kind := candidate.Node.Kind
	if kind != "keyframe" && kind != "video" {
		return false, kernel.ErrConflict
	}
	creates := creationstore.New(tx, creationstore.References{})
	published, err := previewStagePublication(ctx, creates, candidate.Scope, candidate.JobID, candidate.Checkpoint.ResultID, kind)
	if err != nil {
		return false, err
	}
	out := published.Output
	if out.Digest != candidate.Checkpoint.OutputDigest {
		return false, kernel.ErrConflict
	}
	file, err := filevaultstore.NewVersionIdentityQueries(tx).ReadyFileVersion(ctx, out.WorkspaceID, out.FileID, out.FileVersionID)
	if err != nil {
		return false, err
	}
	if file.SHA256 != out.Digest || file.ByteSize != out.ByteSize {
		return false, kernel.ErrConflict
	}
	return true, nil
}

func authorizeAdminRecoveryNodes(ctx context.Context, tx *sql.Tx, scope workflow.DAGScope, in DAGRecoveryInput, nodes []workflow.DAGNodeSpec) error {
	wid := scope.WorkspaceID
	creates := creationstore.New(tx, creationstore.References{})
	current, err := creates.ReadTaskOutcome(ctx, wid, scope.TaskID)
	if err != nil {
		return err
	}
	closed, err := creates.CurrentTaskControlClosed(ctx, wid, scope.TaskID)
	if err != nil {
		return err
	}
	if current.Status != "failed" || closed || len(nodes) == 0 {
		return kernel.ErrConflict
	}
	jobs := workflowstore.New(tx)
	graph, err := jobs.ReadDAG(ctx, wid, in.GraphID)
	if err != nil {
		return err
	}
	facts, err := jobs.ReadDAGNodes(ctx, graph, in.SourceCycle)
	if err != nil {
		return err
	}
	succeeded := make(map[string]bool, len(facts))
	for _, fact := range facts {
		succeeded[fact.Key] = fact.JobState == "succeeded" || fact.ReusedResultID != ""
	}
	var keys []string
	capabilities := make(map[string]bool, 2)
	for _, node := range nodes {
		if succeeded[node.Key] {
			return kernel.ErrConflict
		}
		switch node.Kind {
		case "keyframe":
			keys = append(keys, node.Key)
			capabilities["image.generate"] = true
		case "video":
			keys = append(keys, node.Key)
			capabilities["video.image_to_video"] = true
		case "compose":
			// Dependent composition has no supplier submission to replace.
		default:
			return kernel.ErrConflict
		}
	}
	store := billingstore.New(tx)
	if len(keys) == 0 {
		_, err := store.GenerationQuoteID(ctx, wid, scope.UnitID)
		return err
	}
	if err := store.RequireGenerationAuthority(ctx, wid, scope.UnitID); err != nil {
		return err
	}
	budget, found, err := store.ReadMarketingBudget(ctx, wid, scope.TaskID, false)
	if err != nil {
		return err
	}
	if !found || budget.ProjectID != scope.ProjectID || budget.BaseUnitID != scope.UnitID {
		return kernel.ErrConflict
	}
	for capability := range capabilities {
		line, err := m1StageLine(budget.Lines, capability)
		if err != nil {
			return err
		}
		closed, err := store.GenerationLineClosed(ctx, wid, scope.UnitID, line.Key)
		if err != nil {
			return err
		}
		if closed {
			return kernel.ErrConflict
		}
	}
	source := workflow.TaskWaitRecoverySource{GraphID: in.GraphID, RunID: scope.RunID, Cycle: in.SourceCycle}
	return requireReplaceableSampleJobs(ctx, tx, wid, source, keys)
}
