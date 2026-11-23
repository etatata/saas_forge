package apiserver

import (
	"context"
	"net/http"
	"os"
	"time"

	"dianying.local/backend/internal/application"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/httpapi/admin"
	"dianying.local/backend/internal/httpapi/callbacks"
	"dianying.local/backend/internal/httpapi/merchant"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/monitoring"
	"dianying.local/backend/internal/ops"
	"dianying.local/backend/internal/payment"
	"dianying.local/backend/internal/platformconfig"
	"dianying.local/backend/internal/telemetry"
	"dianying.local/backend/internal/workspace"
	"github.com/gin-gonic/gin"
)

type Options struct {
	Identity             *identity.Service
	Assets               *assets.Service
	Catalog              *catalog.Service
	SystemLibrary        *assets.SystemLibrary
	Creation             *creation.Service
	Production           *application.Service
	MerchantUsage        *application.MerchantUsage
	WorkAssessments      *application.WorkAssessments
	TaskInputSupplements *application.TaskInputSupplements
	WorkAppealRepairs    *application.WorkAppealRepairs
	DAGRecovery          *application.AdminDAGRecovery
	Credits              *ops.Service
	Payment              *payment.Service
	Tickets              *ops.Tickets
	Notifications        *application.MerchantNotifications
	CreditQueries        func(identity.Session) *ops.CreditQueries
	Tasks                func(identity.Session) *monitoring.Tasks
	Calls                func(identity.Session) *monitoring.Calls
	TaskReports          func(identity.Session) *monitoring.TaskReports
	Parameters           platformconfig.Operations
	Workspaces           func(identity.Session) *workspace.Service
	MemberFeeSettings    *application.MemberFeeSettings
	Telemetry            telemetry.Ports
}

func NewMerchantRouter(options ...Options) http.Handler {
	return newRouter(identity.Merchant, options...)
}
func NewAdminRouter(options ...Options) http.Handler { return newRouter(identity.Admin, options...) }

func newRouter(domain identity.Domain, options ...Options) http.Handler {
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.HandleMethodNotAllowed = true
	var option Options
	if len(options) > 0 {
		option = options[0]
	}
	if option.Telemetry.Logger == nil {
		option.Telemetry.Logger = telemetry.NewSlogLogger(os.Stderr)
	}
	if option.Telemetry.Metrics == nil {
		option.Telemetry.Metrics = telemetry.NoopMetrics{}
	}
	if option.Telemetry.Tracer == nil {
		option.Telemetry.Tracer = telemetry.NoopTracer{}
	}
	r.Use(middleware.RequestID(), middleware.SecurityHeaders(), middleware.AccessLog(option.Telemetry), middleware.MetricsMiddleware(option.Telemetry), middleware.TracingMiddleware(option.Telemetry), middleware.Recovery())
	r.GET("/api/v1/health/live", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "alive"})
	})
	if domain == identity.Merchant {
		merchant.Register(r, option.Identity, option.Assets, option.Catalog, option.Creation, option.Workspaces)
		if option.Creation != nil {
			merchant.RegisterStoryboardDocumentsOnRouter(r, option.Identity, option.Creation)
		}
		merchant.RegisterStoryboardProduction(r, option.Identity, option.Production)
		merchant.RegisterWorkFiles(r, option.Identity, option.Production)
		merchant.RegisterMarketingRequests(r, option.Identity, option.Production)
		merchant.RegisterMarketingQuotes(r, option.Identity, option.Production)
		merchant.RegisterTaskInputSupplements(r, option.Identity, option.TaskInputSupplements)
		merchant.RegisterBillingUsage(r, option.Identity, option.MerchantUsage)
		merchant.RegisterMemberFeeSettings(r, option.Identity, option.MemberFeeSettings)
		merchant.RegisterNotifications(r, option.Identity, option.Notifications)

		callbacks.Register(r)
	}
	if domain == identity.Admin {
		admin.Register(r, option.Identity, option.Catalog, option.SystemLibrary, option.Parameters)
		admin.RegisterCreditOperations(r, option.Identity, option.Credits, option.CreditQueries)
		admin.RegisterPaymentOperations(r, option.Identity, option.Payment)
		admin.RegisterTickets(r, option.Identity, option.Tickets)
		admin.RegisterWorkspaceTasks(r, option.Identity, option.Tasks)
		admin.RegisterDAGRecovery(r, option.Identity, adminDAGRecoveryActions(option.DAGRecovery))
		admin.RegisterAICalls(r, option.Identity, option.Calls)
		admin.RegisterTaskReports(r, option.Identity, option.TaskReports)
		admin.RegisterTaskInputSupplements(r, option.Identity, adminTaskInputActions(option.TaskInputSupplements))
		admin.RegisterWorkReview(r, option.Identity, adminWorkReviewActions(option.WorkAssessments, option.WorkAppealRepairs))
	}
	r.GET("/api/v1/health/ready", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := option.Identity.CheckReady(ctx); err != nil {
			protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
			return
		}
		c.JSON(200, gin.H{"status": "ready"})
	})
	r.NoRoute(func(c *gin.Context) { protocol.PublicError(c, http.StatusNotFound, "NOT_FOUND", "http.notFound") })
	r.NoMethod(func(c *gin.Context) {
		protocol.PublicError(c, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "http.methodNotAllowed")
	})
	return r
}
