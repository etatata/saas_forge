package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type workflowExecutionBackend struct {
	transactions workflowstore.LeaseTransactions
	creation     *creation.Service
	leases       *workflow.Leases
	now          func() time.Time
}

func NewWorkflowExecutionBackend(transactions workflowstore.LeaseTransactions, create *creation.Service, clocks ...func() time.Time) WorkflowExecutionBackend {
	now := time.Now
	if len(clocks) == 1 && clocks[0] != nil {
		now = clocks[0]
	}
	return &workflowExecutionBackend{transactions: transactions, creation: create, now: now, leases: workflowstore.NewLeases(transactions)}
}
func (b *workflowExecutionBackend) Claim(ctx context.Context, owner string, routes []workflow.JobRoute, ttl time.Duration) (workflow.LeasedJob, bool, error) {
	return b.leases.Claim(ctx, owner, routes, ttl)
}
func (b *workflowExecutionBackend) Heartbeat(ctx context.Context, p workflow.JobProof, ttl time.Duration) (workflow.LeasedJob, error) {
	return b.leases.Heartbeat(ctx, p, ttl)
}
func (b *workflowExecutionBackend) Load(ctx context.Context, job workflow.LeasedJob) (WorkflowStageInput, error) {
	if b == nil || b.creation == nil {
		return WorkflowStageInput{}, ErrWorkerUnavailable
	}
	var out WorkflowStageInput
	err := workflowstore.WithinLeaseTx(ctx, b.transactions, func(tx *sql.Tx) error {
		jobs := workflowstore.New(tx)
		command, err := workflow.ExecutionCommandTx(ctx, jobs, job)
		if err != nil {
			return err
		}
		input, err := b.creation.ExecutionRequestInputTx(ctx, creationstore.New(tx, creationstore.References{}), creation.RequestExecutionIdentity{WorkspaceID: job.WorkspaceID, ProjectID: command.ProjectID, TaskID: job.VideoTaskID, RequestID: job.RequestID, WorkflowType: job.WorkflowType})
		if err != nil {
			return err
		}
		if err = requireM1ProductionScope(command, input.SamplePolicy, command.Production.UnitID); err != nil {
			return err
		}
		if err = requireRequestReferenceLicenses(ctx, tx, b.creation, job.WorkspaceID, input, b.now().UTC()); err != nil {
			return err
		}
		if len(command.Storyboard) > 0 {
			var doc creation.StoryboardDocument
			if json.Unmarshal(command.Storyboard, &doc) != nil {
				return kernel.ErrConflict
			}
			if err = requireFrozenStoryboardLicenses(ctx, tx, b.creation, job.WorkspaceID, input, doc, b.now().UTC()); err != nil {
				return err
			}
		}
		if err := workflow.RequireExecutionLeaseTx(ctx, jobs, job); err != nil {
			return err
		}
		out = WorkflowStageInput{Job: job, Request: input, Command: command}
		return nil
	})
	if err != nil {
		return WorkflowStageInput{}, err
	}
	return out, nil
}
func (b *workflowExecutionBackend) Complete(ctx context.Context, job workflow.LeasedJob, action string, result WorkflowStageResult) error {
	if result.Publish == nil || result.Deferral != nil {
		return kernel.ErrInvalid
	}
	return workflowstore.WithinLeaseTx(ctx, b.transactions, func(tx *sql.Tx) error {
		if result.AuthorizePublish != nil {
			if err := result.AuthorizePublish(ctx, tx); err != nil {
				return err
			}
		}
		jobs := workflowstore.New(tx)
		if err := workflow.RequireExecutionIdentityTx(ctx, jobs, job); err != nil {
			return err
		}
		_, err := workflow.CompleteJobTx(ctx, jobs, job.Proof(), workflow.JobCompletion{ID: action, Status: result.Status}, func(ctx context.Context, r workflow.JobResult) error { return result.Publish(ctx, tx, r) })
		return err
	})
}

func (b *workflowExecutionBackend) Defer(ctx context.Context, job workflow.LeasedJob, action string, wait WorkflowStageDeferral) error {
	return workflowstore.WithinLeaseTx(ctx, b.transactions, func(tx *sql.Tx) error {
		jobs := workflowstore.New(tx)
		if err := workflow.RequireExecutionIdentityTx(ctx, jobs, job); err != nil {
			return err
		}
		_, err := workflow.DeferJobTx(ctx, jobs, job.Proof(), workflow.JobDeferralInput{ID: action, Reason: wait.Reason, NextRunAt: wait.Until})
		return err
	})
}

// The task filter is part of the locking SELECT, before acquiring a lease.
func NewTaskScopedWorkflowExecutionBackend(transactions workflowstore.LeaseTransactions, create *creation.Service, wid, task string, clocks ...func() time.Time) (WorkflowExecutionBackend, error) {
	if !resourceIDForOutcome(wid, task) || transactions == nil || create == nil {
		return nil, kernel.ErrInvalid
	}
	backend := NewWorkflowExecutionBackend(transactions, create, clocks...).(*workflowExecutionBackend)
	backend.leases = workflowstore.NewTaskLeases(transactions, wid, task)
	return backend, nil
}

// Maintenance is swept outside the fenced publication transaction. A crash
// after completion leaves durable sources for the next claim/restart.
func WithM1Reconciliation(base WorkflowExecutionBackend, reconcile func(context.Context) error, suspend ...func(context.Context, workflow.LeasedJob) (WorkflowStageDeferral, error)) WorkflowExecutionBackend {
	b := &m1ReconciledBackend{WorkflowExecutionBackend: base, reconcile: reconcile}
	if len(suspend) == 1 {
		b.suspend = suspend[0]
	}
	return b
}

type m1ReconciledBackend struct {
	WorkflowExecutionBackend
	reconcile func(context.Context) error
	suspend   func(context.Context, workflow.LeasedJob) (WorkflowStageDeferral, error)
}

var errM1LocalCompositionOnly = errors.New("M1 accounting retry limits claims to local composition")

func (b *m1ReconciledBackend) Claim(ctx context.Context, owner string, routes []workflow.JobRoute, ttl time.Duration) (workflow.LeasedJob, bool, error) {
	if e := b.reconcile(ctx); e != nil {
		if errors.Is(e, errM1GenerationSuspended) {
			return workflow.LeasedJob{}, false, nil
		}
		if errors.Is(e, errM1LocalCompositionOnly) {
			for _, route := range routes {
				if route.WorkflowType == "marketing_video" && workflow.IsCompositionJobKind(route.Kind) {
					job, found, claimErr := b.WorkflowExecutionBackend.Claim(ctx, owner, []workflow.JobRoute{route}, ttl)
					if found || claimErr != nil {
						return job, found, claimErr
					}
				}
			}
		}
		return workflow.LeasedJob{}, false, e
	}
	return b.WorkflowExecutionBackend.Claim(ctx, owner, routes, ttl)
}
func (b *m1ReconciledBackend) Complete(ctx context.Context, job workflow.LeasedJob, action string, result WorkflowStageResult) error {
	wait, e := b.CompleteOrDefer(ctx, job, action, result)
	if e != nil {
		return e
	}
	if wait != nil {
		return errM1GenerationSuspended
	}
	return nil
}
func (b *m1ReconciledBackend) CompleteOrDefer(ctx context.Context, job workflow.LeasedJob, action string, result WorkflowStageResult) (*WorkflowStageDeferral, error) {
	if e := b.WorkflowExecutionBackend.Complete(ctx, job, action, result); e != nil {
		if !errors.Is(e, errM1GenerationSuspended) || b.suspend == nil {
			return nil, e
		}
		wait, e := b.suspend(ctx, job)
		if e != nil {
			return nil, e
		}
		if e = b.Defer(ctx, job, action, wait); e != nil {
			return nil, e
		}
		return &wait, nil
	}
	if e := b.reconcile(ctx); e != nil && !errors.Is(e, errM1GenerationSuspended) {
		// The fenced result is durable. A subsequent claim will continue
		// only local composition until accounting is available again.
		if !errors.Is(e, errM1LocalCompositionOnly) || job.WorkflowType != "marketing_video" || (job.Kind != "video" && job.Kind != workflow.TaskWaitRecoveryVideo && !workflow.IsCompositionJobKind(job.Kind)) {
			return nil, e
		}
	}
	return nil, nil
}

func (b *m1ReconciledBackend) Defer(ctx context.Context, job workflow.LeasedJob, action string, wait WorkflowStageDeferral) error {
	base, ok := b.WorkflowExecutionBackend.(WorkflowDeferralBackend)
	if !ok {
		return ErrWorkerUnavailable
	}
	if e := base.Defer(ctx, job, action, wait); e != nil {
		return e
	}
	if e := b.reconcile(ctx); e != nil && !errors.Is(e, errM1GenerationSuspended) {
		return e
	}
	return nil
}
