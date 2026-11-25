package usecase

import (
	"context"
	"sync"
)

type ProviderManager interface {
	ActivateProvider(context.Context, string) error
}

type ProviderConfig struct {
	Key       string
	SecretRef string
	Enabled   bool
}

type ConfigService struct {
	mu        sync.RWMutex
	providers map[string]ProviderConfig
	active    string
}

func NewConfigService() *ConfigService {
	return &ConfigService{providers: map[string]ProviderConfig{}}
}

func (s *ConfigService) SetProvider(config ProviderConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providers[config.Key] = config
}

func (s *ConfigService) ActivateProvider(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	config, ok := s.providers[key]
	if !ok || !config.Enabled {
		return false
	}
	s.active = key
	return true
}

func (s *ConfigService) ActiveProvider() (ProviderConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	config, ok := s.providers[s.active]
	return config, ok
}

func (s *ConfigService) Providers() []ProviderConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]ProviderConfig, 0, len(s.providers))
	for _, config := range s.providers {
		result = append(result, config)
	}
	return result
}
