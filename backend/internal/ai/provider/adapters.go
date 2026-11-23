package provider

import "context"

type configured struct{ key string }

func (p configured) Key() string { return p.key }
func (p configured) Execute(_ context.Context, input Input) (Output, error) {
	return Output{Provider: p.key, ProviderRunID: "queued", Status: "queued", Result: input.Payload}, nil
}

func OpenRouter() Adapter { return configured{key: "openrouter"} }
func Replicate() Adapter  { return configured{key: "replicate"} }
func FalAI() Adapter      { return configured{key: "fal.ai"} }
