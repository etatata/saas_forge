package provider

import (
	"context"
	"sync"
)

type Simulator struct {
	mu     sync.Mutex
	Runs   map[string]Output
	Errors map[string]error
}

func NewSimulator() *Simulator {
	return &Simulator{Runs: map[string]Output{}, Errors: map[string]error{}}
}

func (*Simulator) Key() string { return "simulator" }

func (s *Simulator) Execute(_ context.Context, input Input) (Output, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Errors[input.Capability]; err != nil {
		return Output{Provider: "simulator", Status: "failed", RetryableError: true}, err
	}
	output := Output{Provider: "simulator", ProviderRunID: "sim-1", Status: "succeeded", Result: input.Payload}
	s.Runs[input.Capability] = output
	return output, nil
}
