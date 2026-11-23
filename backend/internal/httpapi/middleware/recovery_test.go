package middleware

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecoveryTurnsUnwrittenPanicIntoStableEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID(), Recovery())
	r.GET("/panic", func(*gin.Context) { panic("secret panic") })
	res := httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/panic", nil))
	if res.Code != 500 || !contains(res.Body.String(), "INTERNAL_ERROR") || contains(res.Body.String(), "secret panic") {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestRecoveryDoesNotAppendJSONAfterPartialResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID(), Recovery())
	r.GET("/partial", func(c *gin.Context) { c.String(202, "partial"); panic("late") })
	res := httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/partial", nil))
	if res.Code != 202 || res.Body.String() != "partial" {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestRecoveryPreservesAbortHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID(), Recovery())
	r.GET("/abort", func(*gin.Context) { panic(http.ErrAbortHandler) })
	res := httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/abort", nil))
	if res.Code != 200 || res.Body.Len() != 0 {
		t.Fatalf("status=%d body=%q", res.Code, res.Body.String())
	}
}

func contains(value, part string) bool {
	for i := 0; i+len(part) <= len(value); i++ {
		if value[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
