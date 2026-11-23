package provider

import "context"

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

type Adapter interface {
	Key() string
	Execute(context.Context, Input) (Output, error)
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
