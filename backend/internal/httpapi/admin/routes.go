package admin

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	adminoverview "saasforge.local/backend/internal/admin/overview"
	adminusecase "saasforge.local/backend/internal/admin/usecase"
	contentmodel "saasforge.local/backend/internal/content"
	identityfacts "saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/platformconfig"
	subscriptionusecase "saasforge.local/backend/internal/subscription/usecase"
	"saasforge.local/backend/internal/workspace"
)

type SessionVerifier func(string) bool
type ActorResolver func(string) (string, bool)
type StepUpVerifier func(string, string) bool
type Auditor interface {
	AppendAudit(context.Context, adminusecase.AuditRecord) error
}

type SubscriptionReconciler interface {
	ReconcileFromProvider(context.Context, string, subscriptionusecase.SubscriptionProvider) (subscriptionusecase.Subscription, bool, error)
}

type ContentPublisher interface {
	Publish(context.Context, string, string) error
}

type ContentDirectPublisher interface {
	PublishDirect(context.Context, string, string, string, string, map[string]any, map[string]any) error
}

type ContentWorkflow interface {
	SaveContentDraft(context.Context, string, string, string, string, map[string]any, map[string]any, string) error
	Review(context.Context, string, string, string, string) error
	PublishKind(context.Context, string, string, []string) error
}

type ContentWithdrawer interface {
	Withdraw(context.Context, string, string, string) error
}

type PlatformConfigPermissionChecker func(context.Context, string, string) bool

// UserAdminSurface is the canonical user administration boundary. The actor
// is passed separately so implementations can re-read current Admin
// permissions inside the operation transaction.
type UserAdminSurface interface {
	ListUsers(context.Context, string, string, string, int) (identityfacts.UserPage, error)
	GetUser(context.Context, string, string) (identityfacts.UserDetail, error)
	SetUserStatus(context.Context, string, string, bool, string) (identityfacts.UserSummary, error)
}

// WorkspaceAdminSurface is the canonical workspace administration boundary.
// Implementations own row locks and the audit write for restrictions.
type WorkspaceAdminSurface interface {
	ListAdminWorkspaces(context.Context, string, string, string, int) (workspace.AdminWorkspacePage, error)
	GetAdminWorkspace(context.Context, string, string) (workspace.AdminWorkspaceDetail, error)
	SetWorkspaceRestriction(context.Context, string, string, bool, string) (workspace.AdminWorkspaceDetail, error)
}

// FreshAdminSessionVerifier verifies the five-minute MFA reauthentication
// window for a signed Admin session. It is deliberately separate from
// StepUpVerifier so high-risk account and workspace writes cannot silently
// fall back to a static deployment secret.
type FreshAdminSessionVerifier func(context.Context, string, string) bool

type Dependencies struct {
	Auth                  AuthService
	CookieSecure          bool
	VerifySession         SessionVerifier
	ResolveActor          ActorResolver
	Auditor               Auditor
	Provider              adminusecase.ProviderManager
	Operations            adminusecase.OperationWriter
	StepUp                StepUpVerifier
	Credits               adminusecase.CreditsAdjuster
	Payment               adminusecase.RefundProcessor
	Prices                adminusecase.PricePublisher
	Subscription          SubscriptionReconciler
	SubscriptionProvider  subscriptionusecase.SubscriptionProvider
	Content               ContentPublisher
	SiteDesign            SiteDesignManager
	SiteDesignRevalidator SiteDesignRevalidator
	PlatformConfig        platformconfig.Manager
	CheckPermission       PlatformConfigPermissionChecker
	UserAdmin             UserAdminSurface
	WorkspaceAdmin        WorkspaceAdminSurface
	Overview              adminoverview.Reader
	FreshAdminSession     FreshAdminSessionVerifier
}

func NewRouter(deps Dependencies) *gin.Engine {
	router := gin.New()
	Register(router, deps)
	return router
}

func Register(router *gin.Engine, deps Dependencies) {
	registerAuth(router, deps)
	registerAdminDirectory(router, deps.Auth)
	authorizedWithFresh := func(c *gin.Context, permission string, write, requireFresh bool) bool {
		if deps.Auth != nil {
			if requireFresh {
				return authorizeAdminSession(c, deps.Auth, permission, write)
			}
			return authorizeAdminSessionWithoutFresh(c, deps.Auth, permission, write)
		}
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
			csrf, csrfErr := c.Request.Cookie("saasforge_csrf")
			if csrfErr != nil || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-CSRF-Token")), []byte(csrf.Value)) != 1 {
				c.JSON(http.StatusForbidden, gin.H{"error": "csrf_invalid"})
				return false
			}
			if requireFresh && deps.StepUp != nil && !deps.StepUp(cookie.Value, c.GetHeader("X-Admin-Step-Up")) {
				c.JSON(http.StatusForbidden, gin.H{"error": "step_up_required"})
				return false
			}
		}
		if permission != "" && deps.CheckPermission != nil && !deps.CheckPermission(c.Request.Context(), c.GetString("admin_actor_id"), permission) {
			c.JSON(http.StatusForbidden, gin.H{"error": "permission_required"})
			return false
		}
		return true
	}
	authorized := func(c *gin.Context, permission string, write bool) bool {
		return authorizedWithFresh(c, permission, write, true)
	}
	platformConfigAuthorized := func(c *gin.Context, permission string, write bool) bool {
		if !authorized(c, permission, write) {
			return false
		}
		if deps.Auth == nil && (deps.CheckPermission == nil || !deps.CheckPermission(c.Request.Context(), c.GetString("admin_actor_id"), permission)) {
			c.JSON(http.StatusForbidden, gin.H{"error": "platform_config_permission_required"})
			return false
		}
		return true
	}
	permissionAuthorizedWithFresh := func(c *gin.Context, permission string, write, requireFresh bool) bool {
		if !authorizedWithFresh(c, permission, write, requireFresh) {
			return false
		}
		if deps.Auth != nil {
			return true
		}
		if deps.CheckPermission != nil && !deps.CheckPermission(c.Request.Context(), c.GetString("admin_actor_id"), permission) {
			c.JSON(http.StatusForbidden, gin.H{"error": "permission_required"})
			return false
		}
		if write && requireFresh {
			cookie, err := c.Request.Cookie("saasforge_admin_session")
			if err != nil || deps.FreshAdminSession == nil || !deps.FreshAdminSession(c.Request.Context(), cookie.Value, c.GetString("admin_actor_id")) {
				c.JSON(http.StatusForbidden, gin.H{"error": "reauthentication_required"})
				return false
			}
		}
		return true
	}
	permissionAuthorized := func(c *gin.Context, permission string, write bool) bool {
		return permissionAuthorizedWithFresh(c, permission, write, true)
	}
	permissionAuthorizedWithoutFresh := func(c *gin.Context, permission string, write bool) bool {
		return permissionAuthorizedWithFresh(c, permission, write, false)
	}
	parsePage := func(c *gin.Context) (int, bool) {
		limit := 20
		if value := c.Query("limit"); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 1 || parsed > 100 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_pagination"})
				return 0, false
			}
			limit = parsed
		}
		return limit, true
	}
	adminError := func(c *gin.Context, err error, fallback string) {
		switch {
		case errors.Is(err, kernel.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "not_found"})
		case errors.Is(err, kernel.ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		case errors.Is(err, kernel.ErrConflict):
			c.JSON(http.StatusConflict, gin.H{"error": "conflict"})
		case errors.Is(err, kernel.ErrInvalid):
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": fallback})
		}
	}
	noStore := func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
	}
	if deps.Overview != nil {
		router.GET("/api/v1/admin/overview", func(c *gin.Context) {
			if !authorized(c, "", false) {
				return
			}
			result, err := deps.Overview.Read(c.Request.Context(), c.GetString("admin_actor_id"))
			if err != nil {
				adminError(c, err, "overview_read_failed")
				return
			}
			noStore(c)
			c.JSON(http.StatusOK, result)
		})
	}
	if deps.UserAdmin != nil {
		router.GET("/api/v1/admin/users", func(c *gin.Context) {
			if !permissionAuthorized(c, "user.read", false) {
				return
			}
			limit, ok := parsePage(c)
			if !ok {
				return
			}
			page, err := deps.UserAdmin.ListUsers(c.Request.Context(), c.GetString("admin_actor_id"), c.Query("q"), c.Query("cursor"), limit)
			if err != nil {
				adminError(c, err, "user_list_failed")
				return
			}
			noStore(c)
			c.JSON(http.StatusOK, page)
		})
		router.GET("/api/v1/admin/users/:userId", func(c *gin.Context) {
			if !permissionAuthorized(c, "user.read", false) {
				return
			}
			detail, err := deps.UserAdmin.GetUser(c.Request.Context(), c.GetString("admin_actor_id"), c.Param("userId"))
			if err != nil {
				adminError(c, err, "user_read_failed")
				return
			}
			noStore(c)
			c.JSON(http.StatusOK, detail)
		})
		for _, item := range []struct {
			path     string
			disabled bool
		}{
			{path: "disable", disabled: true},
			{path: "restore", disabled: false},
		} {
			item := item
			router.POST("/api/v1/admin/users/:userId/"+item.path, func(c *gin.Context) {
				if !permissionAuthorized(c, "user.manage", true) {
					return
				}
				var input struct {
					Reason string `json:"reason"`
				}
				if err := c.ShouldBindJSON(&input); err != nil || input.Reason == "" {
					c.JSON(http.StatusBadRequest, gin.H{"error": "reason_required"})
					return
				}
				result, err := deps.UserAdmin.SetUserStatus(c.Request.Context(), c.GetString("admin_actor_id"), c.Param("userId"), item.disabled, input.Reason)
				if err != nil {
					adminError(c, err, "user_status_update_failed")
					return
				}
				noStore(c)
				c.JSON(http.StatusOK, result)
			})
		}
	}
	if deps.WorkspaceAdmin != nil {
		router.GET("/api/v1/admin/workspaces", func(c *gin.Context) {
			if !permissionAuthorized(c, "user.read", false) {
				return
			}
			limit, ok := parsePage(c)
			if !ok {
				return
			}
			page, err := deps.WorkspaceAdmin.ListAdminWorkspaces(c.Request.Context(), c.GetString("admin_actor_id"), c.Query("q"), c.Query("cursor"), limit)
			if err != nil {
				adminError(c, err, "workspace_list_failed")
				return
			}
			noStore(c)
			c.JSON(http.StatusOK, page)
		})
		router.GET("/api/v1/admin/workspaces/:workspaceId", func(c *gin.Context) {
			if !permissionAuthorized(c, "user.read", false) {
				return
			}
			detail, err := deps.WorkspaceAdmin.GetAdminWorkspace(c.Request.Context(), c.GetString("admin_actor_id"), c.Param("workspaceId"))
			if err != nil {
				adminError(c, err, "workspace_read_failed")
				return
			}
			noStore(c)
			c.JSON(http.StatusOK, detail)
		})
		for _, item := range []struct {
			path     string
			restrict bool
		}{
			{path: "restrict", restrict: true},
			{path: "unrestrict", restrict: false},
		} {
			item := item
			router.POST("/api/v1/admin/workspaces/:workspaceId/"+item.path, func(c *gin.Context) {
				if !permissionAuthorized(c, "user.manage", true) {
					return
				}
				var input struct {
					Reason string `json:"reason"`
				}
				if err := c.ShouldBindJSON(&input); err != nil || input.Reason == "" {
					c.JSON(http.StatusBadRequest, gin.H{"error": "reason_required"})
					return
				}
				result, err := deps.WorkspaceAdmin.SetWorkspaceRestriction(c.Request.Context(), c.GetString("admin_actor_id"), c.Param("workspaceId"), item.restrict, input.Reason)
				if err != nil {
					adminError(c, err, "workspace_restriction_update_failed")
					return
				}
				noStore(c)
				c.JSON(http.StatusOK, result)
			})
		}
	}
	if deps.PlatformConfig != nil {
		registerStorageControl(router, deps, platformConfigAuthorized)
		router.GET("/api/v1/admin/platform-config/:namespace", func(c *gin.Context) {
			if !platformConfigAuthorized(c, "platform-config.read", false) {
				return
			}
			version, ok, err := deps.PlatformConfig.Current(c.Request.Context(), c.Param("namespace"))
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "platform_config_read_failed"})
				return
			}
			if !ok {
				c.JSON(http.StatusNotFound, gin.H{"error": "platform_config_not_found"})
				return
			}
			c.JSON(http.StatusOK, configVersionResponse(version))
		})
		router.GET("/api/v1/admin/platform-config/:namespace/history", func(c *gin.Context) {
			if !platformConfigAuthorized(c, "platform-config.read", false) {
				return
			}
			items, err := deps.PlatformConfig.History(c.Request.Context(), c.Param("namespace"))
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "platform_config_history_failed"})
				return
			}
			rows := make([]platformConfigVersion, 0, len(items))
			for _, version := range items {
				rows = append(rows, configVersionResponse(version))
			}
			c.JSON(http.StatusOK, gin.H{"items": rows})
		})
		router.POST("/api/v1/admin/platform-config/:namespace/draft", func(c *gin.Context) {
			if !platformConfigAuthorized(c, "platform-config.configure", true) {
				return
			}
			var input struct {
				Payload                map[string]any `json:"payload"`
				Reason, IdempotencyKey string
			}
			if c.ShouldBindJSON(&input) != nil || input.Payload == nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "platform_config_invalid_draft"})
				return
			}
			if input.IdempotencyKey == "" {
				input.IdempotencyKey = c.GetHeader("Idempotency-Key")
			}
			if input.IdempotencyKey == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "idempotency_key_required"})
				return
			}
			version, err := deps.PlatformConfig.SaveDraft(c.Request.Context(), c.Param("namespace"), input.Payload, c.GetString("admin_actor_id"), input.Reason, input.IdempotencyKey)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "platform_config_draft_failed"})
				return
			}
			if c.Param("namespace") != "storage" && !recordAudit(c, deps, "platform_config.draft", "platform_config", c.Param("namespace")) {
				return
			}
			c.JSON(http.StatusCreated, configVersionResponse(version))
		})
		router.POST("/api/v1/admin/platform-config/:namespace/test", func(c *gin.Context) {
			if !platformConfigAuthorized(c, "platform-config.configure", true) {
				return
			}
			var input struct {
				Payload map[string]any `json:"payload"`
			}
			if c.ShouldBindJSON(&input) != nil || input.Payload == nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "platform_config_invalid_test"})
				return
			}
			var probeError error
			namespace := c.Param("namespace")
			if platformconfig.AIProvider(namespace) != "" {
				manager, ok := deps.PlatformConfig.(interface {
					ProbeAIRequest(context.Context, string, int64, string, string) error
				})
				revision, valid := input.Payload["revision"].(float64)
				if !ok || !valid || revision < 1 || revision != float64(int64(revision)) || len(input.Payload) != 1 || c.GetHeader("Idempotency-Key") == "" {
					c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_ai_probe"})
					return
				}
				probeError = manager.ProbeAIRequest(c.Request.Context(), namespace, int64(revision), c.GetString("admin_actor_id"), c.GetHeader("Idempotency-Key"))
			} else {
				probeError = deps.PlatformConfig.Test(c.Request.Context(), namespace, input.Payload)
			}
			if probeError != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "platform_config_probe_failed"})
				return
			}
			if platformconfig.AIProvider(namespace) == "" && !recordAudit(c, deps, "platform_config.test", "platform_config", c.Param("namespace")) {
				return
			}
			c.JSON(http.StatusOK, gin.H{"status": "passed"})
		})
		router.POST("/api/v1/admin/platform-config/:namespace/publish", func(c *gin.Context) {
			if !platformConfigAuthorized(c, "platform-config.configure", true) {
				return
			}
			var input struct {
				Revision, ExpectedRevision int64
				Reason, IdempotencyKey     string
			}
			if c.ShouldBindJSON(&input) != nil || input.Revision < 1 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "platform_config_invalid_publish"})
				return
			}
			if input.IdempotencyKey == "" {
				input.IdempotencyKey = c.GetHeader("Idempotency-Key")
			}
			if input.IdempotencyKey == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "idempotency_key_required"})
				return
			}
			version, err := deps.PlatformConfig.Publish(c.Request.Context(), c.Param("namespace"), input.Revision, input.ExpectedRevision, c.GetString("admin_actor_id"), input.Reason, input.IdempotencyKey)
			if err != nil {
				c.JSON(http.StatusConflict, gin.H{"error": "platform_config_publish_failed"})
				return
			}
			if c.Param("namespace") != "storage" && !recordAudit(c, deps, "platform_config.publish", "platform_config", c.Param("namespace")) {
				return
			}
			c.JSON(http.StatusOK, configVersionResponse(version))
		})
		router.POST("/api/v1/admin/platform-config/:namespace/rollback", func(c *gin.Context) {
			if !platformConfigAuthorized(c, "platform-config.configure", true) {
				return
			}
			var input struct {
				Revision, ExpectedRevision int64
				Reason, IdempotencyKey     string
			}
			if c.ShouldBindJSON(&input) != nil || input.Revision < 1 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "platform_config_invalid_rollback"})
				return
			}
			if input.IdempotencyKey == "" {
				input.IdempotencyKey = c.GetHeader("Idempotency-Key")
			}
			if input.IdempotencyKey == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "idempotency_key_required"})
				return
			}
			version, err := deps.PlatformConfig.Rollback(c.Request.Context(), c.Param("namespace"), input.Revision, input.ExpectedRevision, c.GetString("admin_actor_id"), input.Reason, input.IdempotencyKey)
			if err != nil {
				c.JSON(http.StatusConflict, gin.H{"error": "platform_config_rollback_failed"})
				return
			}
			if c.Param("namespace") != "storage" && !recordAudit(c, deps, "platform_config.rollback", "platform_config", c.Param("namespace")) {
				return
			}
			c.JSON(http.StatusOK, configVersionResponse(version))
		})
	}
	router.GET("/api/v1/admin/providers", func(c *gin.Context) {
		if !authorized(c, "catalog.read", false) {
			return
		}
		keys := []string{"openrouter", "replicate", "fal.ai"}
		if manager, ok := deps.PlatformConfig.(interface {
			AIProviders(context.Context) ([]platformconfig.AIProviderSummary, error)
		}); ok {
			items, err := manager.AIProviders(c.Request.Context())
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "provider_config_unavailable"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"providers": keys, "items": items})
			return
		}
		c.JSON(http.StatusOK, gin.H{"providers": keys, "items": []platformconfig.AIProviderSummary{}})
	})
	router.GET("/api/v1/admin/site-design", func(c *gin.Context) {
		if !authorized(c, "content.read", false) {
			return
		}
		if deps.SiteDesign == nil {
			c.JSON(http.StatusOK, gin.H{"items": []SiteDesignRecord{}})
			return
		}
		items, err := deps.SiteDesign.List(c.Request.Context(), c.Query("environment"), c.Query("scope_type"), c.Query("scope_id"), c.Query("locale"))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "site_design_read_failed"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items})
	})
	for _, action := range []struct {
		name string
		run  func(context.Context, SiteDesignInput) (SiteDesignRecord, error)
	}{
		{"draft", func(ctx context.Context, input SiteDesignInput) (SiteDesignRecord, error) {
			if deps.SiteDesign == nil {
				return SiteDesignRecord{}, nil
			}
			return deps.SiteDesign.SaveDraft(ctx, input)
		}},
		{"validate", func(ctx context.Context, input SiteDesignInput) (SiteDesignRecord, error) {
			if deps.SiteDesign == nil {
				return SiteDesignRecord{}, nil
			}
			return deps.SiteDesign.Validate(ctx, input)
		}},
		{"publish", func(ctx context.Context, input SiteDesignInput) (SiteDesignRecord, error) {
			if deps.SiteDesign == nil {
				return SiteDesignRecord{}, nil
			}
			return deps.SiteDesign.Publish(ctx, input)
		}},
		{"revoke", func(ctx context.Context, input SiteDesignInput) (SiteDesignRecord, error) {
			if deps.SiteDesign == nil {
				return SiteDesignRecord{}, nil
			}
			return deps.SiteDesign.Revoke(ctx, input)
		}},
		{"rollback", func(ctx context.Context, input SiteDesignInput) (SiteDesignRecord, error) {
			if deps.SiteDesign == nil {
				return SiteDesignRecord{}, nil
			}
			return deps.SiteDesign.Rollback(ctx, input)
		}},
	} {
		action := action
		router.POST("/api/v1/admin/site-design/"+action.name, func(c *gin.Context) {
			permission := "content.configure"
			if action.name == "publish" || action.name == "revoke" || action.name == "rollback" {
				permission = "content.publish"
			}
			if !authorized(c, permission, true) {
				return
			}
			var input SiteDesignInput
			if err := c.ShouldBindJSON(&input); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_site_design"})
				return
			}
			if input.IdempotencyKey == "" {
				input.IdempotencyKey = c.GetHeader("Idempotency-Key")
			}
			if input.IdempotencyKey == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "idempotency_key_required"})
				return
			}
			result, err := action.run(c.Request.Context(), input)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "site_design_" + action.name + "_failed"})
				return
			}
			if (action.name == "publish" || action.name == "revoke" || action.name == "rollback") && deps.SiteDesignRevalidator != nil {
				if err := deps.SiteDesignRevalidator.Revalidate(c.Request.Context(), input); err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": "site_design_revalidation_failed"})
					return
				}
			}
			if !recordAudit(c, deps, "site_design."+action.name, "site_design", input.ScopeID) {
				return
			}
			c.JSON(http.StatusOK, gin.H{"item": result, "status": action.name})
		})
	}
	router.POST("/api/v1/admin/site-design/preview", func(c *gin.Context) {
		if !authorized(c, "content.configure", true) {
			return
		}
		var input SiteDesignInput
		if err := c.ShouldBindJSON(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_site_design"})
			return
		}
		if deps.SiteDesign == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "site_design_unavailable"})
			return
		}
		value, err := deps.SiteDesign.Preview(c.Request.Context(), input)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "site_design_preview_failed"})
			return
		}
		if !recordAudit(c, deps, "site_design.preview", "site_design", input.ScopeID) {
			return
		}
		c.Header("X-Robots-Tag", "noindex, nofollow, noarchive")
		c.Header("Cache-Control", "private, no-store")
		c.JSON(http.StatusOK, value)
	})
	router.POST("/api/v1/admin/providers/:provider/activate", func(c *gin.Context) {
		if !authorized(c, "catalog.configure", true) {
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
		if !authorized(c, "catalog.read", false) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"capabilities": []any{}})
	})
	router.GET("/api/v1/admin/catalog/tiers", func(c *gin.Context) {
		if !authorized(c, "catalog.read", false) {
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, []any{})
	})
	router.POST("/api/v1/admin/prices", func(c *gin.Context) {
		if !authorized(c, "price.publish", true) {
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
		if !authorized(c, "credits.adjust", true) {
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
		if !authorized(c, "refund.process", true) {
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
		if !authorized(c, "finance.configure", true) {
			return
		}
		if deps.Subscription != nil && deps.SubscriptionProvider != nil {
			if _, _, err := deps.Subscription.ReconcileFromProvider(c.Request.Context(), c.Param("subscription"), deps.SubscriptionProvider); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "subscription_reconcile_failed"})
				return
			}
		}
		if !recordAudit(c, deps, "subscription.reconcile", "subscription", c.Param("subscription")) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"subscription_id": c.Param("subscription"), "status": "queued"})
	})
	router.POST("/api/v1/admin/content/publish", func(c *gin.Context) {
		var input struct {
			Kind, Locale, Slug, Title string
			Body, SEO                 map[string]any
		}
		if err := c.ShouldBindJSON(&input); err != nil || input.Locale == "" || input.Slug == "" || deps.Content == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_content_publish"})
			return
		}
		if input.Kind != "" {
			if input.Kind != "blog_post" && input.Kind != "documentation" || input.Title == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_content_publish"})
				return
			}
			if !permissionAuthorizedWithoutFresh(c, "content.publish", true) {
				return
			}
			direct, ok := deps.Content.(ContentDirectPublisher)
			if !ok {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "content_direct_publish_unavailable"})
				return
			}
			seo, err := contentmodel.NormalizeSEO(input.Title, input.SEO)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_content_seo"})
				return
			}
			if err := direct.PublishDirect(c.Request.Context(), input.Kind, input.Locale, input.Slug, input.Title, input.Body, seo); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "content_publish_failed"})
				return
			}
			if !recordAudit(c, deps, "content.publish", "content_entry", input.Kind+":"+input.Locale+":"+input.Slug) {
				return
			}
			c.JSON(http.StatusAccepted, gin.H{"status": "published", "slug": input.Slug, "locale": input.Locale})
			return
		}
		if !authorized(c, "content.publish", true) {
			return
		}
		if err := deps.Content.Publish(c.Request.Context(), input.Locale, input.Slug); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "content_publish_failed"})
			return
		}
		if !recordAudit(c, deps, "content.publish", "content_entry", input.Slug) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "published", "slug": input.Slug})
	})
	router.POST("/api/v1/admin/content/draft", func(c *gin.Context) {
		if !authorized(c, "content.configure", true) {
			return
		}
		workflow, ok := deps.Content.(ContentWorkflow)
		if !ok {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "content_workflow_unavailable"})
			return
		}
		var input struct {
			Kind, Locale, Slug, Title, Reason string
			Body, SEO                         map[string]any
			UpdatedAt                         string `json:"updatedAt"`
		}
		if c.ShouldBindJSON(&input) != nil || input.Kind == "" || input.Locale == "" || input.Slug == "" || input.Title == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_content_draft"})
			return
		}
		if input.Kind == "blog_post" || input.Kind == "documentation" {
			c.JSON(http.StatusGone, gin.H{"error": "content_editorial_workflow_removed"})
			return
		}
		if err := workflow.SaveContentDraft(c.Request.Context(), input.Kind, input.Locale, input.Slug, input.Title, input.Body, input.SEO, input.UpdatedAt); err != nil {
			c.JSON(http.StatusConflict, gin.H{"error": "content_draft_conflict"})
			return
		}
		if !recordAudit(c, deps, "content.draft", "content_entry", input.Kind+":"+input.Locale+":"+input.Slug) {
			return
		}
		c.JSON(http.StatusCreated, gin.H{"status": "draft", "slug": input.Slug})
	})
	router.POST("/api/v1/admin/content/review", func(c *gin.Context) {
		if !authorized(c, "content_review", true) {
			return
		}
		workflow, ok := deps.Content.(ContentWorkflow)
		if !ok {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "content_workflow_unavailable"})
			return
		}
		var input struct{ Kind, Locale, Slug, Action string }
		if c.ShouldBindJSON(&input) != nil || input.Kind == "" || input.Locale == "" || input.Slug == "" || (input.Action != "review" && input.Action != "approve") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_content_review"})
			return
		}
		if input.Kind == "blog_post" || input.Kind == "documentation" {
			c.JSON(http.StatusGone, gin.H{"error": "content_editorial_workflow_removed"})
			return
		}
		if err := workflow.Review(c.Request.Context(), input.Kind, input.Locale, input.Slug, input.Action); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "content_review_failed"})
			return
		}
		if !recordAudit(c, deps, "content."+input.Action, "content_entry", input.Kind+":"+input.Locale+":"+input.Slug) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": input.Action})
	})
	router.POST("/api/v1/admin/content/publish-localized", func(c *gin.Context) {
		if !authorized(c, "content.publish", true) {
			return
		}
		workflow, ok := deps.Content.(ContentWorkflow)
		if !ok {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "content_workflow_unavailable"})
			return
		}
		var input struct {
			Kind, Slug string
			Locales    []string
		}
		if c.ShouldBindJSON(&input) != nil || input.Kind == "" || input.Slug == "" || len(input.Locales) != 2 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_content_publish"})
			return
		}
		if input.Kind == "blog_post" || input.Kind == "documentation" {
			c.JSON(http.StatusGone, gin.H{"error": "content_editorial_workflow_removed"})
			return
		}
		if err := workflow.PublishKind(c.Request.Context(), input.Kind, input.Slug, input.Locales); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "content_publish_failed"})
			return
		}
		if !recordAudit(c, deps, "content.publish", "content_entry", input.Kind+":"+input.Slug) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "published", "slug": input.Slug})
	})
	router.POST("/api/v1/admin/content/withdraw", func(c *gin.Context) {
		if !permissionAuthorized(c, "content.publish", true) {
			return
		}
		var input struct {
			Kind, Locale, Slug string
			Confirmed          bool `json:"confirmed"`
		}
		if c.ShouldBindJSON(&input) != nil || input.Kind == "" || input.Locale == "" || input.Slug == "" || !input.Confirmed {
			c.JSON(http.StatusBadRequest, gin.H{"error": "content_withdraw_confirmation_required"})
			return
		}
		withdrawer, ok := deps.Content.(ContentWithdrawer)
		if !ok {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "content_workflow_unavailable"})
			return
		}
		if err := withdrawer.Withdraw(c.Request.Context(), input.Kind, input.Locale, input.Slug); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "content_withdraw_failed"})
			return
		}
		if !recordAudit(c, deps, "content.withdraw", "content_entry", input.Kind+":"+input.Locale+":"+input.Slug) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "withdrawn", "slug": input.Slug})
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
