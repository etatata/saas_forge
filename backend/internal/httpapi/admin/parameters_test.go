package admin

import (
	"net/http/httptest"
	"testing"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/platformconfig"
	"github.com/gin-gonic/gin"
)

func TestParameterRoutesRejectNilCapabilities(t *testing.T) {
	var typedNil *platformconfig.Service
	for name, capability := range map[string]platformconfig.Operations{"nil": nil, "typed nil": typedNil} {
		t.Run(name, func(t *testing.T) {
			r := gin.New()
			registerAdminParameters(r.Group("/admin"), capability, func(*gin.Context) identity.Session { return identity.Session{} }, func(c *gin.Context, status int, value any, err error) {
				t.Fatal("unavailable capability reached a response callback")
			})
			out := httptest.NewRecorder()
			r.ServeHTTP(out, httptest.NewRequest("GET", "/admin/operations/parameters", nil))
			if out.Code != 503 {
				t.Fatalf("status=%d body=%s", out.Code, out.Body.String())
			}
		})
	}
}
