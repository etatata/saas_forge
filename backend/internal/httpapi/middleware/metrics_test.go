package middleware

import (
	"context"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/telemetry"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"testing"
)

type metricSink struct{ items []telemetry.Metric }

func (s *metricSink) Observe(_ context.Context, m telemetry.Metric) { s.items = append(s.items, m) }
func TestMetricsUsesFixedLowCardinalityLabels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &metricSink{}
	r := gin.New()
	r.Use(MetricsMiddleware(telemetry.Ports{Metrics: sink}))
	r.GET("/users/:id", func(*gin.Context) {})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/users/secret", nil))
	if len(sink.items) != 2 || sink.items[0].Labels["route"] != "/users/:id" || sink.items[0].Labels["status"] != "200" {
		t.Fatalf("metrics=%+v", sink.items)
	}
}

func TestMetricsCarriesStablePublicErrorCode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := &metricSink{}
	r := gin.New()
	r.Use(MetricsMiddleware(telemetry.Ports{Metrics: sink}))
	r.GET("/denied", func(c *gin.Context) { protocol.PublicError(c, 403, "ORIGIN_REJECTED", "auth.originRejected") })
	out := httptest.NewRecorder()
	r.ServeHTTP(out, httptest.NewRequest("GET", "/denied", nil))
	if len(sink.items) != 2 || sink.items[0].Labels["error_code"] != "ORIGIN_REJECTED" {
		t.Fatalf("metrics=%+v", sink.items)
	}
}
