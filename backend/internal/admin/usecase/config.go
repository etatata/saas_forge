package usecase

import "sync"

type ProviderConfig struct {
	Key       string
	SecretRef string
	Enabled   bool
}

type ConfigService struct {
	mu        sync.RWMutex
	providers map[string]ProviderConfig
}

func NewConfigService() *ConfigService {
	return &ConfigService{providers: map[string]ProviderConfig{}}
}

func (s *ConfigService) SetProvider(config ProviderConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providers[config.Key] = config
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
