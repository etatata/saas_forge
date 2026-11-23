package telemetry

import "context"

type Metric struct {
	Name   string
	Value  float64
	Labels map[string]string
}
type Metrics interface{ Observe(context.Context, Metric) }
type NoopMetrics struct{}

func (NoopMetrics) Observe(context.Context, Metric) {}
