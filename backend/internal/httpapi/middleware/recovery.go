package middleware

import (
	"dianying.local/backend/internal/httpapi/protocol"
	"github.com/gin-gonic/gin"
	"net/http"
)

func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				c.Set("panic_outcome", true)
				if recovered == http.ErrAbortHandler {
					c.Abort()
					return
				}
				if !c.Writer.Written() {
					protocol.SetErrorCode(c, "INTERNAL_ERROR")
					c.JSON(http.StatusInternalServerError, gin.H{"code": "INTERNAL_ERROR", "messageKey": "service.internalError", "params": gin.H{}, "details": []any{}, "requestId": c.GetString("request_id")})
				}
				c.Abort()
			}
		}()
		c.Next()
	}
}
