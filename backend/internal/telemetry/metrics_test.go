package telemetry

import (
	"context"
	"testing"
)

func TestNoopMetricsDoesNotInventEvents(t *testing.T) {
	var m Metrics = NoopMetrics{}
	m.Observe(context.Background(), Metric{Name: "request_total", Labels: map[string]string{"method": "GET"}})
}
