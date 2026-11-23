package middleware

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestIDIgnoresClientValueAndWritesResponseAndContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID())
	r.GET("/ok", func(c *gin.Context) {
		if c.GetString("request_id") == "" {
			t.Fatal("missing request id")
		}
		c.Status(204)
	})
	req := httptest.NewRequest(http.MethodGet, "/ok", nil)
	req.Header.Set("X-Request-ID", "client-id")
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	if got := res.Header().Get("X-Request-ID"); got == "" || got == "client-id" {
		t.Fatalf("response request id=%q", got)
	}
}
