package execution

import "errors"

type Status string

const (
	Queued    Status = "queued"
	Running   Status = "running"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Canceled  Status = "canceled"
)

type Run struct {
	ID             string
	Status         Status
	Provider       string
	ProviderRunID  string
	Attempts       int
	CreditsSettled bool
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
