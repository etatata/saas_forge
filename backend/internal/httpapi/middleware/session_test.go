package middleware

import (
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"testing"
)

func TestPoliciesRejectNilIdentityWithoutPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, handler := range []gin.HandlerFunc{BrowserPolicy(nil, identity.Merchant), RequireSession(nil, identity.Merchant, "session")} {
		r := gin.New()
		r.Use(handler)
		r.GET("/", func(*gin.Context) {})
		res := httptest.NewRecorder()
		r.ServeHTTP(res, httptest.NewRequest("GET", "http://merchant.test/", nil))
		if res.Code != 503 {
			t.Fatalf("status=%d", res.Code)
		}
	}
}
