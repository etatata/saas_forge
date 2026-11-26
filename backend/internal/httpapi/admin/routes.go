package admin

import (
	"context"
	"crypto/subtle"
	"net/http"

	"github.com/gin-gonic/gin"
	adminusecase "saasforge.local/backend/internal/admin/usecase"
)

type SessionVerifier func(string) bool
type ActorResolver func(string) (string, bool)
type StepUpVerifier func(string, string) bool
type Auditor interface {
	AppendAudit(context.Context, adminusecase.AuditRecord) error
}

type Dependencies struct {
	VerifySession SessionVerifier
	ResolveActor  ActorResolver
	Auditor       Auditor
	Provider      adminusecase.ProviderManager
	Operations    adminusecase.OperationWriter
	StepUp        StepUpVerifier
	Credits       adminusecase.CreditsAdjuster
	Payment       adminusecase.RefundProcessor
	Prices        adminusecase.PricePublisher
}

func NewRouter(deps Dependencies) *gin.Engine {
	router := gin.New()
	Register(router, deps)
	return router
}

func Register(router *gin.Engine, deps Dependencies) {
	authorized := func(c *gin.Context, write bool) bool {
		cookie, err := c.Request.Cookie("saasforge_admin_session")
		if err != nil || deps.VerifySession == nil || !deps.VerifySession(cookie.Value) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "admin_auth_required"})
			return false
		}
		if deps.ResolveActor != nil {
			actor, ok := deps.ResolveActor(cookie.Value)
			if !ok || actor == "" {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "admin_actor_required"})
				return false
			}
			c.Set("admin_actor_id", actor)
		}
		if write {
			csrf, csrfErr := c.Request.Cookie("saasforge_admin_csrf")
			if csrfErr != nil || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-CSRF-Token")), []byte(csrf.Value)) != 1 {
				c.JSON(http.StatusForbidden, gin.H{"error": "csrf_invalid"})
				return false
			}
			if deps.StepUp != nil && !deps.StepUp(cookie.Value, c.GetHeader("X-Admin-Step-Up")) {
				c.JSON(http.StatusForbidden, gin.H{"error": "step_up_required"})
				return false
			}
		}
		return true
	}
	router.GET("/api/v1/admin/providers", func(c *gin.Context) {
		if !authorized(c, false) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"providers": []string{"openrouter", "replicate", "fal.ai", "bailian"}})
	})
	router.POST("/api/v1/admin/providers/:provider/activate", func(c *gin.Context) {
		if !authorized(c, true) {
			return
		}
		if !recordAudit(c, deps, "provider.activate", "ai_provider", c.Param("provider")) {
			return
		}
		if deps.Provider != nil {
			if err := deps.Provider.ActivateProvider(c.Request.Context(), c.Param("provider")); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "provider_activation_failed"})
				return
			}
		}
		if !recordOperation(c, deps, "provider.activate", "ai_provider", c.Param("provider")) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"active_provider": c.Param("provider")})
	})
	router.GET("/api/v1/admin/capabilities", func(c *gin.Context) {
		if !authorized(c, false) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"capabilities": []any{}})
	})
	router.POST("/api/v1/admin/prices", func(c *gin.Context) {
		if !authorized(c, true) {
			return
		}
		var input struct {
			CapabilityID string `json:"capability_id"`
			ProviderID   string `json:"provider_id"`
			Credits      int64  `json:"credits"`
		}
		if err := c.ShouldBindJSON(&input); err != nil || input.CapabilityID == "" || input.ProviderID == "" || input.Credits < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_price"})
			return
		}
		if deps.Prices != nil {
			if err := deps.Prices.PublishPrice(c.Request.Context(), input.CapabilityID, input.ProviderID, input.Credits); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "price_publish_failed"})
				return
			}
		}
		if !recordOperation(c, deps, "price.publish", "ai_price", input.CapabilityID) {
			return
		}
		if !recordAudit(c, deps, "price.publish", "ai_price", input.CapabilityID) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "published"})
	})
	router.POST("/api/v1/admin/credits/adjustments", func(c *gin.Context) {
		if !authorized(c, true) {
			return
		}
		var input struct {
			WorkspaceID    string `json:"workspace_id"`
			Amount         int64  `json:"amount"`
			Reason         string `json:"reason"`
			IdempotencyKey string `json:"idempotency_key"`
		}
		if err := c.ShouldBindJSON(&input); err != nil || input.WorkspaceID == "" || input.Amount == 0 || input.Reason == "" || input.IdempotencyKey == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_credit_adjustment"})
			return
		}
		if deps.Credits != nil {
			if err := deps.Credits.AdjustCredits(c.Request.Context(), input.WorkspaceID, input.Amount, input.Reason, input.IdempotencyKey); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "credit_adjustment_failed"})
				return
			}
		}
		if !recordOperation(c, deps, "credits.adjust", "workspace", input.WorkspaceID) {
			return
		}
		if !recordAudit(c, deps, "credits.adjust", "credits", "") {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "recorded"})
	})
	router.POST("/api/v1/admin/refunds/:refund", func(c *gin.Context) {
		if !authorized(c, true) {
			return
		}
		if deps.Payment != nil {
			if err := deps.Payment.Refund(c.Request.Context(), c.Param("refund")); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "refund_failed"})
				return
			}
		}
		if !recordOperation(c, deps, "payment.refund", "payment_order", c.Param("refund")) {
			return
		}
		if !recordAudit(c, deps, "payment.refund", "payment_order", c.Param("refund")) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"refund_id": c.Param("refund"), "status": "queued"})
	})
	router.POST("/api/v1/admin/subscriptions/:subscription/reconcile", func(c *gin.Context) {
		if !authorized(c, true) {
			return
		}
		if !recordAudit(c, deps, "subscription.reconcile", "subscription", c.Param("subscription")) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"subscription_id": c.Param("subscription"), "status": "queued"})
	})
}

func recordOperation(c *gin.Context, deps Dependencies, action, resourceType, resourceID string) bool {
	if deps.Operations == nil {
		return true
	}
	key := c.GetHeader("Idempotency-Key")
	if key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "idempotency_key_required"})
		return false
	}
	if err := deps.Operations.RecordOperation(c.Request.Context(), adminusecase.OperationRecord{
		ActorUserID: c.GetString("admin_actor_id"), Action: action, ResourceType: resourceType,
		ResourceID: resourceID, IdempotencyKey: key,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "operation_record_failed"})
		return false
	}
	return true
}

func recordAudit(c *gin.Context, deps Dependencies, action, resourceType, resourceID string) bool {
	if deps.Auditor == nil {
		return true
	}
	actor := c.GetString("admin_actor_id")
	if actor == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin_actor_required"})
		return false
	}
	if err := deps.Auditor.AppendAudit(c.Request.Context(), adminusecase.AuditRecord{ActorUserID: actor, Action: action, ResourceType: resourceType, ResourceID: resourceID}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "audit_failed"})
		return false
	}
	return true
}
