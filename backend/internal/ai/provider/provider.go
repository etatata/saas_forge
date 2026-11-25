package provider

import (
	"context"
	"errors"
)

type Input struct {
	Capability string
	Model      string
	Payload    []byte
}

type Output struct {
	Provider       string
	ProviderRunID  string
	Status         string
	Result         []byte
	RetryableError bool
}

type Callback struct {
	Payload   []byte
	Signature string
}

type CallbackEvent struct {
	EventID string
	Payload []byte
}

type Usage struct {
	InputTokens  int64
	OutputTokens int64
	CostMinor    int64
}

type ErrorClass string

const (
	ErrorRetryable ErrorClass = "retryable"
	ErrorPermanent ErrorClass = "permanent"
	ErrorUnknown   ErrorClass = "unknown"
)

type Adapter interface {
	Key() string
	Execute(context.Context, Input) (Output, error)
	Submit(context.Context, Input) (Output, error)
	Query(context.Context, string) (Output, error)
	Cancel(context.Context, string) error
	VerifyCallback(context.Context, Callback) (CallbackEvent, error)
	GetResult(context.Context, string) ([]byte, error)
	NormalizeUsage([]byte) (Usage, error)
	ClassifyError(error) ErrorClass
}

func classifyError(err error) ErrorClass {
	if err == nil {
		return ""
	}
	var retryable interface{ Retryable() bool }
	if errors.As(err, &retryable) && retryable.Retryable() {
		return ErrorRetryable
	}
	return ErrorUnknown
}

type Registry struct{ adapters map[string]Adapter }

func NewRegistry(adapters ...Adapter) *Registry {
	r := &Registry{adapters: make(map[string]Adapter, len(adapters))}
	for _, adapter := range adapters {
		r.adapters[adapter.Key()] = adapter
	}
	return r
}

func (r *Registry) Resolve(key string) (Adapter, bool) {
	adapter, ok := r.adapters[key]
	return adapter, ok
}
