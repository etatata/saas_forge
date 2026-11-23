package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"github.com/gin-gonic/gin"
)

func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			raw = [16]byte{}
		}
		id := hex.EncodeToString(raw[:])
		c.Set("request_id", id)
		c.Header("X-Request-ID", id)
		c.Next()
	}
}
