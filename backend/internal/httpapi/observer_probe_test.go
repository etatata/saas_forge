package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestHTTPContractObserverRejectsLateResponseHeaders(t *testing.T) {
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestHTTPContractObserverProbeHelper$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "TEST_HTTP_CONTRACT_OBSERVER_PROBE=late-header")
	raw, e := cmd.CombinedOutput()
	if e == nil {
		t.Fatal("observer accepted a response whose Content-Type was written after status commit")
	}
	if !strings.Contains(string(raw), "HTTP contract getLiveness status=200: missing or invalid response media type") {
		t.Fatal("observer probe failed for a different reason")
	}
}

func TestHTTPContractObserverProbeHelper(t *testing.T) {
	if os.Getenv("TEST_HTTP_CONTRACT_OBSERVER_PROBE") != "late-header" {
		return
	}
	r := gin.New()
	r.GET("/api/v1/health/live", func(c *gin.Context) {
		c.Writer.WriteHeader(200)
		c.Writer.WriteHeaderNow()
		c.Header("Content-Type", "application/json")
		_, _ = c.Writer.WriteString(`{"status":"alive"}`)
	})
	out := httptest.NewRecorder()
	validateContractResponses(t, r, "merchant").ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/api/v1/health/live", nil))
}
