package application

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

var ErrWorkerUnavailable = errors.New("workflow worker unavailable")
var ErrWorkerShutdown = errors.New("workflow worker shutdown timeout")
var ErrStageExecution = errors.New("workflow stage execution failed")

type WorkflowWorkerConfig struct {
	PollInterval, LeaseTTL, HeartbeatInterval, DatabaseTimeout, JobTimeout, ShutdownTimeout time.Duration
}

type WorkflowStageInput struct {
	Job     workflow.LeasedJob
	Request creation.InputContent
	Command workflow.ExecutionCommand
}

type WorkflowStageResult struct {
	Status string
	// AuthorizePublish locks current actor/project gates before the result
	// transaction takes the job lock. It must not read private execution input.
	AuthorizePublish func(context.Context, *sql.Tx) error
	Publish          func(context.Context, *sql.Tx, workflow.JobResult) error
	Deferral         *WorkflowStageDeferral
}

type WorkflowStageDeferral struct {
	Until  time.Time
	Reason string
}

type WorkflowDeferralBackend interface {
	Defer(context.Context, workflow.LeasedJob, string, WorkflowStageDeferral) error
}

// Conditional completion may return a committed deferral only after its result
// transaction rolled back and the original fenced wait committed instead.
type WorkflowConditionalCompletionBackend interface {
	CompleteOrDefer(context.Context, workflow.LeasedJob, string, WorkflowStageResult) (*WorkflowStageDeferral, error)
}

type WorkflowStageHandler struct {
	Route   workflow.JobRoute
	Execute func(context.Context, WorkflowStageInput) (WorkflowStageResult, error)
}

type WorkflowExecutionBackend interface {
	Claim(context.Context, string, []workflow.JobRoute, time.Duration) (workflow.LeasedJob, bool, error)
	Heartbeat(context.Context, workflow.JobProof, time.Duration) (workflow.LeasedJob, error)
	Load(context.Context, workflow.LeasedJob) (WorkflowStageInput, error)
	Complete(context.Context, workflow.LeasedJob, string, WorkflowStageResult) error
}

type WorkflowWorker struct {
	Backend  WorkflowExecutionBackend
	Handlers []WorkflowStageHandler
	Config   WorkflowWorkerConfig
	Observe  func(WorkflowWorkerEvent)
}

type WorkflowWorkerEvent struct{ Event, Outcome, ErrorKind string }

func (c WorkflowWorkerConfig) valid() bool {
	return c.PollInterval > 0 && c.PollInterval <= time.Minute &&
		c.LeaseTTL >= time.Millisecond && c.LeaseTTL <= 5*time.Minute && c.LeaseTTL%time.Microsecond == 0 &&
		c.HeartbeatInterval > 0 && c.HeartbeatInterval < c.LeaseTTL &&
		c.DatabaseTimeout > 0 && c.DatabaseTimeout < c.LeaseTTL && c.DatabaseTimeout <= time.Minute &&
		c.HeartbeatInterval+c.DatabaseTimeout < c.LeaseTTL &&
		c.JobTimeout >= c.DatabaseTimeout && c.JobTimeout <= 24*time.Hour &&
		c.ShutdownTimeout > 0 && c.ShutdownTimeout <= time.Minute
}

type workflowRunner struct {
	backend  WorkflowExecutionBackend
	handlers map[workflow.JobRoute]WorkflowStageHandler
	routes   []workflow.JobRoute
	config   WorkflowWorkerConfig
	observe  func(WorkflowWorkerEvent)
}

func (w *WorkflowWorker) runner() (workflowRunner, error) {
	if w == nil || w.Backend == nil || len(w.Handlers) == 0 {
		return workflowRunner{}, ErrWorkerUnavailable
	}
	if !w.Config.valid() {
		return workflowRunner{}, kernel.ErrInvalid
	}
	r := workflowRunner{backend: w.Backend, config: w.Config, observe: w.Observe, handlers: map[workflow.JobRoute]WorkflowStageHandler{}}
	for _, h := range w.Handlers {
		if h.Execute == nil {
			return workflowRunner{}, kernel.ErrInvalid
		}
		if _, duplicate := r.handlers[h.Route]; duplicate {
			return workflowRunner{}, kernel.ErrInvalid
		}
		r.handlers[h.Route] = h
		r.routes = append(r.routes, h.Route)
	}
	var err error
	r.routes, err = workflow.NormalizeJobRoutes(r.routes)
	if err != nil {
		return workflowRunner{}, err
	}
	return r, nil
}

func (w *WorkflowWorker) Validate() error { _, err := w.runner(); return err }

func (w *WorkflowWorker) Run(ctx context.Context) (result error) {
	r, err := w.runner()
	if err != nil {
		return err
	}
	r.emit("workflow.ready", "ok", "")
	defer func() {
		outcome, kind := "ok", ""
		if result != nil {
			outcome, kind = "error", "execution"
			if errors.Is(result, ErrWorkerShutdown) {
				kind = "shutdown_timeout"
			}
		}
		r.emit("workflow.stopped", outcome, kind)
	}()
	owner := kernel.NewID()
	for ctx.Err() == nil {
		claim, cancel := context.WithTimeout(ctx, r.config.DatabaseTimeout)
		job, found, err := r.backend.Claim(claim, owner, r.routes, r.config.LeaseTTL)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			r.emit("workflow.claim.failed", "error", "storage")
			return err
		}
		if !found {
			timer := time.NewTimer(r.config.PollInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
			continue
		}
		r.emit("workflow.job.started", "ok", "")
		if err := r.step(ctx, job); err != nil {
			if ctx.Err() != nil && !errors.Is(err, ErrWorkerShutdown) {
				return nil
			}
			kind := "execution"
			if errors.Is(err, workflow.ErrLeaseLost) {
				kind = "lease_lost"
			} else if errors.Is(err, ErrWorkerShutdown) {
				kind = "shutdown_timeout"
			}
			r.emit("workflow.job.failed", "error", kind)
			return err
		}
	}
	return nil
}

func (r workflowRunner) emit(event, outcome, kind string) {
	if r.observe != nil {
		r.observe(WorkflowWorkerEvent{Event: event, Outcome: outcome, ErrorKind: kind})
	}
}

type workflowExecutionResult struct {
	result WorkflowStageResult
	err    error
}

func (r workflowRunner) step(parent context.Context, job workflow.LeasedJob) error {
	h, registered := r.handlers[workflow.JobRoute{WorkflowType: job.WorkflowType, Kind: job.Kind}]
	if !registered {
		return kernel.ErrConflict
	}
	ctx, cancel := context.WithTimeout(parent, r.config.JobTimeout)
	defer cancel()
	done := make(chan workflowExecutionResult, 1)
	go func() {
		out := workflowExecutionResult{}
		defer func() {
			if recover() != nil {
				out = workflowExecutionResult{err: ErrStageExecution}
			}
			done <- out
		}()
		read, stop := context.WithTimeout(ctx, r.config.DatabaseTimeout)
		input, err := r.backend.Load(read, job)
		stop()
		if err != nil {
			out.err = err
			return
		}
		if input.Job != job {
			out.err = kernel.ErrConflict
			return
		}
		if ctx.Err() != nil {
			out.err = ctx.Err()
			return
		}
		out.result, out.err = h.Execute(ctx, input)
	}()
	ticker := time.NewTicker(r.config.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			cancel()
			if err := waitWorkflowDrain(done, r.config.ShutdownTimeout); err != nil {
				return err
			}
			return ctx.Err()
		case <-ticker.C:
			beat, stop := context.WithTimeout(ctx, r.config.DatabaseTimeout)
			_, err := r.backend.Heartbeat(beat, job.Proof(), r.config.LeaseTTL)
			stop()
			if err != nil {
				cancel()
				if waitErr := waitWorkflowDrain(done, r.config.ShutdownTimeout); waitErr != nil {
					return waitErr
				}
				return err
			}
		case out := <-done:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if out.err != nil {
				return out.err
			}
			var deferred WorkflowDeferralBackend
			if wait := out.result.Deferral; wait != nil {
				if out.result.Publish != nil || out.result.AuthorizePublish != nil || out.result.Status != "" || wait.Until.IsZero() || !workflow.ValidJobDeferralReason(wait.Reason) {
					return kernel.ErrInvalid
				}
				var ok bool
				deferred, ok = r.backend.(WorkflowDeferralBackend)
				if !ok {
					return ErrWorkerUnavailable
				}
			} else if out.result.Publish == nil || (out.result.Status != "succeeded" && out.result.Status != "failed") {
				return kernel.ErrInvalid
			}
			// Heartbeats and publication never compete: the coordinator stops
			// renewing before the final fenced result transaction starts.
			write, stop := context.WithTimeout(ctx, r.config.DatabaseTimeout)
			defer stop()
			published := make(chan workflowExecutionResult, 1)
			go func() {
				x := workflowExecutionResult{}
				defer func() {
					if recover() != nil {
						x.err = ErrStageExecution
					}
					published <- x
				}()
				if out.result.Deferral != nil {
					x.result.Deferral = out.result.Deferral
					x.err = deferred.Defer(write, job, kernel.NewID(), *out.result.Deferral)
				} else if conditional, ok := r.backend.(WorkflowConditionalCompletionBackend); ok {
					x.result.Deferral, x.err = conditional.CompleteOrDefer(write, job, kernel.NewID(), out.result)
					if wait := x.result.Deferral; x.err == nil && wait != nil && (wait.Until.IsZero() || !workflow.ValidJobDeferralReason(wait.Reason)) {
						x.err = kernel.ErrInvalid
					}
				} else {
					x.err = r.backend.Complete(write, job, kernel.NewID(), out.result)
				}
			}()
			select {
			case result := <-published:
				if result.err == nil {
					if result.result.Deferral != nil {
						r.emit("workflow.job.deferred", "ok", "")
					} else {
						r.emit("workflow.job.completed", "ok", "")
					}
				}
				return result.err
			case <-ctx.Done():
				stop()
				if err := waitWorkflowDrain(published, r.config.ShutdownTimeout); err != nil {
					return err
				}
				return ctx.Err()
			case <-write.Done():
				stop()
				if err := waitWorkflowDrain(published, r.config.ShutdownTimeout); err != nil {
					return err
				}
				return write.Err()
			}
		}
	}
}

func waitWorkflowDrain(done <-chan workflowExecutionResult, limit time.Duration) error {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
		return ErrWorkerShutdown
	}
}
