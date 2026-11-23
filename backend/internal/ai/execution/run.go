package execution

import "errors"

type Status string

const (
	Queued    Status = "queued"
	Running   Status = "running"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Canceled  Status = "canceled"
	Unknown   Status = "unknown"
)

type Run struct {
	ID             string
	Status         Status
	Provider       string
	ProviderRunID  string
	Attempts       int
	CreditsSettled bool
	Events         map[string]struct{}
}

func (r *Run) ApplyWebhook(eventID, status, providerRunID string) bool {
	if eventID == "" {
		return false
	}
	if r.Events == nil {
		r.Events = map[string]struct{}{}
	}
	if _, seen := r.Events[eventID]; seen {
		return false
	}
	r.Events[eventID] = struct{}{}
	if status == "succeeded" && r.Status == Running {
		_ = r.Complete(providerRunID)
	}
	if status == "failed" && r.Status == Running {
		r.Fail(false)
	}
	return true
}

func (r *Run) ApplyPoll(status, providerRunID string) {
	if status == "unknown" && r.Status == Running {
		r.Status = Unknown
		return
	}
	if status == "succeeded" && r.Status == Running {
		_ = r.Complete(providerRunID)
	}
	if status == "failed" && r.Status == Running {
		r.Fail(false)
	}
}

func (r *Run) RecoverFromPoll(status, providerRunID string) {
	if r.Status != Unknown {
		return
	}
	r.Status = Running
	r.ApplyPoll(status, providerRunID)
}

func (r *Run) Start(provider string) error {
	if r.Status != Queued {
		return errors.New("run is not queued")
	}
	r.Status = Running
	r.Provider = provider
	r.Attempts++
	return nil
}

func (r *Run) Complete(providerRunID string) error {
	if r.Status != Running {
		return errors.New("run is not running")
	}
	r.Status = Succeeded
	r.ProviderRunID = providerRunID
	r.CreditsSettled = true
	return nil
}

func (r *Run) Fail(retryable bool) bool {
	if r.Status != Running {
		return false
	}
	if retryable && r.Attempts < 3 {
		r.Status = Queued
		return true
	}
	r.Status = Failed
	return false
}

func (r *Run) Cancel() error {
	if r.Status != Queued && r.Status != Running {
		return errors.New("run cannot be canceled")
	}
	r.Status = Canceled
	return nil
}
