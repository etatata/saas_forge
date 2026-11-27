package platformconfig

import (
	"errors"
	"sync"
)

var ErrSecretNotFound = errors.New("configuration secret not found")

// SecretProvider resolves a reference stored with a configuration snapshot.
// Implementations must keep resolved values out of logs, responses and audits.
type SecretProvider interface {
	Resolve(reference string) (string, error)
}

type MapSecretProvider struct {
	mu     sync.RWMutex
	values map[string]string
}

func NewMapSecretProvider(values map[string]string) *MapSecretProvider {
	copy := make(map[string]string, len(values))
	for key, value := range values {
		copy[key] = value
	}
	return &MapSecretProvider{values: copy}
}

func (p *MapSecretProvider) Resolve(reference string) (string, error) {
	if p == nil || reference == "" {
		return "", ErrSecretNotFound
	}
	p.mu.RLock()
	value, ok := p.values[reference]
	p.mu.RUnlock()
	if !ok || value == "" {
		return "", ErrSecretNotFound
	}
	return value, nil
}
