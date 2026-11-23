package provider

import (
	"context"
	"testing"
)

func TestRegistryContainsConfiguredProviders(t *testing.T) {
	registry := NewRegistry(OpenRouter(), Replicate(), FalAI())
	for _, key := range []string{"openrouter", "replicate", "fal.ai"} {
		if _, ok := registry.Resolve(key); !ok {
			t.Fatalf("provider %q was not registered", key)
		}
	}
}

func TestAdaptersReturnQueuedRuns(t *testing.T) {
	for _, adapter := range []Adapter{OpenRouter(), Replicate(), FalAI()} {
		output, err := adapter.Execute(context.Background(), Input{Capability: "text-generation", Payload: []byte("input")})
		if err != nil {
			t.Fatal(err)
		}
		if output.Provider != adapter.Key() || output.Status != "queued" {
			t.Fatalf("unexpected output: %#v", output)
		}
	}
}
