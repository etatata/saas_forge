package provider

import (
	"context"
	"testing"
)

func TestRegistryContainsConfiguredProviders(t *testing.T) {
	registry := NewRegistry(OpenRouter(), Replicate(), FalAI(), Bailian())
	for _, key := range []string{"openrouter", "replicate", "fal.ai", "bailian"} {
		if _, ok := registry.Resolve(key); !ok {
			t.Fatalf("provider %q was not registered", key)
		}
	}
}

func TestHTTPProviderConstructorsUseStableKeys(t *testing.T) {
	if OpenRouterHTTP("", "", nil).Key() != "openrouter" {
		t.Fatal("openrouter key changed")
	}
	if ReplicateHTTP("", "", nil).Key() != "replicate" {
		t.Fatal("replicate key changed")
	}
	if FalAIHTTP("", "", nil).Key() != "fal.ai" {
		t.Fatal("fal.ai key changed")
	}
	if BailianHTTP("", "", nil).Key() != "bailian" {
		t.Fatal("bailian key changed")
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
