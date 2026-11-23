package provider

import "testing"

func TestRegistryContainsConfiguredProviders(t *testing.T) {
	registry := NewRegistry(OpenRouter(), Replicate(), FalAI())
	for _, key := range []string{"openrouter", "replicate", "fal.ai"} {
		if _, ok := registry.Resolve(key); !ok {
			t.Fatalf("provider %q was not registered", key)
		}
	}
}
