package callbacks

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

type PaymentHandler interface {
	Handle(context.Context, string, string, []byte) error
}

type AIHandler interface {
	Handle(context.Context, string, string, []byte) error
}

type Dependencies struct {
	Payment PaymentHandler
	AI      AIHandler
}

func NewRouter(deps Dependencies) *gin.Engine {
	router := gin.New()
	Register(router, deps)
	return router
}

func Register(router *gin.Engine, deps Dependencies) {
	router.POST("/api/v1/callbacks/stripe", func(c *gin.Context) {
		if deps.Payment == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "payment_callback_unavailable"})
			return
		}
		payload, err := io.ReadAll(io.LimitReader(c.Request.Body, 2<<20))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_callback"})
			return
		}
		if err := deps.Payment.Handle(c.Request.Context(), c.GetHeader("Stripe-Signature"), c.GetHeader("X-Provider-Event-ID"), payload); err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "callback_rejected"})
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "accepted"})
	})
	router.POST("/api/v1/callbacks/ai/:provider", func(c *gin.Context) {
		if deps.AI == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI_callback_unavailable"})
			return
		}
		payload, err := io.ReadAll(io.LimitReader(c.Request.Body, 2<<20))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_callback"})
			return
		}
		if err := deps.AI.Handle(c.Request.Context(), c.Param("provider"), c.GetHeader("X-Provider-Signature"), bytes.Clone(payload)); err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "callback_rejected"})
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "accepted", "provider": c.Param("provider")})
	})
}
