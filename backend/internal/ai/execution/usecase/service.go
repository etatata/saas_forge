// Package usecase coordinates AI execution without exposing database, queue,
// storage, or provider SDK types to the execution domain.
package usecase

import (
	"context"
	"errors"

	"saasforge.local/backend/internal/ai/execution"
	"saasforge.local/backend/internal/ai/provider"
	"saasforge.local/backend/internal/kernel"
)

type StartRequest struct {
	WorkspaceID    string
	Capability     string
	Provider       string
	Credits        int64
	IdempotencyKey string
}

type Reservation struct {
	ID     string
	Amount int64
}

type Job struct {
	RunID          string
	IdempotencyKey string
}

type RunRepository interface {
	Create(context.Context, execution.Run) error
	Find(context.Context, string) (execution.Run, error)
	Update(context.Context, execution.Run) error
}

type CreditsPort interface {
	Reserve(context.Context, string, int64, string) (Reservation, error)
	Settle(context.Context, Reservation, int64) error
	Release(context.Context, Reservation) error
}

type QueuePort interface {
	Enqueue(context.Context, Job) error
}

type ProviderResolver interface {
	Resolve(string) (provider.Adapter, bool)
}

type Service struct {
	runs      RunRepository
	credits   CreditsPort
	queue     QueuePort
	providers ProviderResolver
}

func NewService(runs RunRepository, credits CreditsPort, queue QueuePort, providers ProviderResolver) *Service {
	return &Service{runs: runs, credits: credits, queue: queue, providers: providers}
}

func (s *Service) Start(ctx context.Context, request StartRequest) (execution.Run, error) {
	if s == nil || s.runs == nil || s.credits == nil || s.queue == nil || s.providers == nil {
		return execution.Run{}, errors.New("AI execution dependencies are required")
	}
	if request.WorkspaceID == "" || request.Capability == "" || request.Provider == "" || request.Credits <= 0 || request.IdempotencyKey == "" {
		return execution.Run{}, kernel.ErrInvalid
	}
	if _, ok := s.providers.Resolve(request.Provider); !ok {
		return execution.Run{}, errors.New("AI provider is unavailable")
	}
	reservation, err := s.credits.Reserve(ctx, request.WorkspaceID, request.Credits, "ai:"+request.IdempotencyKey)
	if err != nil {
		return execution.Run{}, err
	}
	run := execution.Run{ID: kernel.NewID(), Status: execution.Queued}
	if err := s.runs.Create(ctx, run); err != nil {
		_ = s.credits.Release(ctx, reservation)
		return execution.Run{}, err
	}
	if err := s.queue.Enqueue(ctx, Job{RunID: run.ID, IdempotencyKey: "ai.run:" + run.ID}); err != nil {
		_ = s.credits.Release(ctx, reservation)
		return execution.Run{}, err
	}
	return run, nil
}

func (s *Service) ApplyWebhook(ctx context.Context, runID, eventID, status, providerRunID string) (bool, error) {
	run, err := s.runs.Find(ctx, runID)
	if err != nil {
		return false, err
	}
	if !run.ApplyWebhook(eventID, status, providerRunID) {
		return false, nil
	}
	return true, s.runs.Update(ctx, run)
}

func (s *Service) ApplyPoll(ctx context.Context, runID, status, providerRunID string) error {
	run, err := s.runs.Find(ctx, runID)
	if err != nil {
		return err
	}
	run.ApplyPoll(status, providerRunID)
	return s.runs.Update(ctx, run)
}

func (s *Service) Cancel(ctx context.Context, runID, providerRunID, providerKey string) error {
	run, err := s.runs.Find(ctx, runID)
	if err != nil {
		return err
	}
	adapter, ok := s.providers.Resolve(providerKey)
	if !ok {
		return errors.New("AI provider is unavailable")
	}
	if providerRunID != "" {
		if err := adapter.Cancel(ctx, providerRunID); err != nil {
			return err
		}
	}
	if err := run.Cancel(); err != nil {
		return err
	}
	return s.runs.Update(ctx, run)
}
