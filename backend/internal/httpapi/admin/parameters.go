package admin

import (
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/platformconfig"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"reflect"
)

func registerAdminParameters(g *gin.RouterGroup, s platformconfig.Operations, session func(*gin.Context) identity.Session, respond func(*gin.Context, int, any, error)) {
	unavailable := s == nil
	if !unavailable {
		value := reflect.ValueOf(s)
		switch value.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
			unavailable = value.IsNil()
		}
	}
	g = g.Group("", func(c *gin.Context) {
		if unavailable {
			protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
			c.Abort()
		}
	})
	g.GET("/operations/parameters", func(c *gin.Context) {
		items, err := s.ListOperationParameters(c.Request.Context(), session(c))
		respond(c, 200, items, err)
	})
	g.GET("/operations/parameters/:key/versions", func(c *gin.Context) {
		items, err := s.ListOperationParameterVersions(c.Request.Context(), session(c), c.Param("key"))
		respond(c, 200, items, err)
	})
	g.POST("/operations/parameters/:key/versions", func(c *gin.Context) {
		var input struct {
			ExpectedVersion string          `json:"expectedVersion"`
			Value           json.RawMessage `json:"value"`
			Reason          string          `json:"reason"`
		}
		if !protocol.DecodeLimited(c, &input, 16<<10) {
			return
		}
		item, err := s.SaveOperationParameterDraft(c.Request.Context(), session(c), c.Param("key"), input.ExpectedVersion, input.Value, input.Reason)
		respond(c, 201, item, err)
	})
	g.POST("/operations/parameters/:key/versions/:version/publish", func(c *gin.Context) {
		item, err := s.PublishOperationParameter(c.Request.Context(), session(c), c.Param("key"), c.Param("version"))
		respond(c, 200, item, err)
	})
	g.POST("/operations/parameters/:key/versions/:version/rollback", func(c *gin.Context) {
		var input struct {
			ExpectedVersion string `json:"expectedVersion"`
			Reason          string `json:"reason"`
		}
		if !protocol.DecodeLimited(c, &input, 4<<10) {
			return
		}
		item, err := s.RollbackOperationParameter(c.Request.Context(), session(c), c.Param("key"), c.Param("version"), input.ExpectedVersion, input.Reason)
		respond(c, 201, item, err)
	})
}
