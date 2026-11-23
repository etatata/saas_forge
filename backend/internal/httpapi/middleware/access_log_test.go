package middleware

import (
	"dianying.local/backend/internal/telemetry"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAccessLogRecordsExactlyOnce(t *testing.T) {
	gin.SetMode(gin.TestMode)
	sink := telemetry.NewRecordSink(4)
	r := gin.New()
	r.Use(RequestID(), AccessLog(telemetry.Ports{Logger: telemetry.NewSinkLogger(sink)}))
	r.GET("/ok", func(c *gin.Context) { c.Status(204) })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ok", nil))
	items := sink.Records()
	if len(items) != 1 || items[0].Status != 204 || items[0].Outcome != "ok" {
		t.Fatalf("records=%+v", items)
	}
}
