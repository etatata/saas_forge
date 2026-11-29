package user

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	"saasforge.local/backend/internal/workspace"
)

type Notification struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	ProjectID  string     `json:"projectId"`
	TaskID     string     `json:"taskId"`
	OccurredAt time.Time  `json:"occurredAt"`
	ReadAt     *time.Time `json:"readAt"`
}

type NotificationPage struct {
	Items      []Notification `json:"items"`
	ReadAt     time.Time      `json:"readAt"`
	NextCursor *string        `json:"nextCursor"`
}

type NotificationRead struct {
	ReadAt time.Time `json:"readAt"`
}

type NotificationSurface interface {
	ListNotifications(context.Context, string, string, string, int) (NotificationPage, error)
	MarkNotificationRead(context.Context, string, string, string) (NotificationRead, error)
}

type CreditWallet struct {
	Available      string `json:"available"`
	Reserved       string `json:"reserved"`
	RefundReserved string `json:"refundReserved"`
}

type CreditSummary struct {
	Settled   string `json:"settled"`
	Returned  string `json:"returned"`
	Net       string `json:"net"`
	TaskCount int    `json:"taskCount"`
}

type CreditLedgerItem struct {
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Amount           string     `json:"amount"`
	PostedAt         time.Time  `json:"postedAt"`
	OriginalEntryID  string     `json:"originalEntryId,omitempty"`
	OriginalAmount   string     `json:"originalAmount,omitempty"`
	OriginalPostedAt *time.Time `json:"originalPostedAt,omitempty"`
}

type CreditUsage struct {
	WorkspaceID string             `json:"workspaceId"`
	TimeZone    string             `json:"timeZone"`
	FromDate    string             `json:"fromDate"`
	BeforeDate  string             `json:"beforeDate"`
	ReadAt      time.Time          `json:"readAt"`
	Wallet      CreditWallet       `json:"wallet"`
	Summary     CreditSummary      `json:"summary"`
	Items       []CreditLedgerItem `json:"items"`
	NextCursor  *string            `json:"nextCursor"`
}

type BillingUsageSurface interface {
	ReadCreditUsage(context.Context, string, string, string, string, string, int) (CreditUsage, error)
}

type CreditsSurface interface {
	ReadCredits(context.Context, string, string, string, int) (CreditUsage, error)
}

type Subscription struct {
	ID                     string    `json:"id"`
	WorkspaceID            string    `json:"workspaceId"`
	PlanKey                string    `json:"planKey"`
	Status                 string    `json:"status"`
	Provider               string    `json:"provider,omitempty"`
	ProviderSubscriptionID string    `json:"providerSubscriptionId,omitempty"`
	PeriodEnd              time.Time `json:"periodEnd"`
}

type SubscriptionSurface interface {
	GetSubscription(context.Context, string, string) (Subscription, error)
}

type PublishedSkill struct {
	SkillID      string           `json:"skillId"`
	Code         string           `json:"code"`
	VersionID    string           `json:"versionId"`
	Version      int              `json:"version"`
	Workflow     string           `json:"workflow"`
	Capabilities []string         `json:"capabilities"`
	Locales      []map[string]any `json:"locales"`
	PublishedAt  time.Time        `json:"publishedAt"`
}

type CatalogSurface interface {
	GetPublishedSkill(context.Context, string, string, string) (PublishedSkill, error)
	GetPublishedSkillVersion(context.Context, string, string, string) (PublishedSkill, error)
}

type PublishedSkillPage struct {
	Items      []PublishedSkill `json:"items"`
	NextCursor *string          `json:"nextCursor"`
}

type CatalogListSurface interface {
	ListPublishedSkills(context.Context, string, string, string, int) (PublishedSkillPage, error)
}

type AIRunStatus string

type AIRun struct {
	ID            string      `json:"id"`
	WorkspaceID   string      `json:"workspaceId"`
	Status        AIRunStatus `json:"status"`
	Provider      string      `json:"provider,omitempty"`
	ProviderRunID string      `json:"providerRunId,omitempty"`
	Credits       string      `json:"credits,omitempty"`
}

type AIRunStartRequest struct {
	WorkspaceID    string
	Capability     string
	Provider       string
	Credits        int64
	IdempotencyKey string
	Input          json.RawMessage
}

type AIRunSurface interface {
	StartAIRun(context.Context, string, AIRunStartRequest) (AIRun, error)
	GetAIRun(context.Context, string, string, string) (AIRun, error)
}

type AIRunPage struct {
	Items      []AIRun `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

type AIRunListSurface interface {
	ListAIRuns(context.Context, string, string, string, int) (AIRunPage, error)
}

type FilevaultSurface interface {
	CreateUpload(context.Context, string, string, UploadInput, string) (Upload, error)
	GetUpload(context.Context, string, string, string) (Upload, error)
	PutUpload(context.Context, string, string, string, io.Reader) (Upload, error)
	CompleteUpload(context.Context, string, string, string) (Upload, error)
}

type UploadInput struct {
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	ByteSize    int64  `json:"byteSize"`
	SHA256      string `json:"sha256"`
	RightsBasis string `json:"rightsBasis"`
}

type Upload struct {
	ID                   string    `json:"id"`
	WorkspaceID          string    `json:"workspaceId"`
	FileID               string    `json:"fileId"`
	VersionID            string    `json:"versionId"`
	Name                 string    `json:"name"`
	OrganizationRevision string    `json:"organizationRevision"`
	FolderID             *string   `json:"folderId"`
	State                string    `json:"state"`
	ExpiresAt            time.Time `json:"expiresAt"`
	SHA256               *string   `json:"sha256"`
	ByteSize             *int64    `json:"byteSize"`
	Media                any       `json:"media"`
	FailureCode          *string   `json:"failureCode"`
	UsableForGeneration  bool      `json:"usableForGeneration"`
	Tags                 []string  `json:"tags,omitempty"`
	Purposes             []string  `json:"purposes,omitempty"`
}

var (
	ErrSurfaceInvalid     = errors.New("surface request is invalid")
	ErrSurfaceConflict    = errors.New("surface request conflicts")
	ErrSurfaceNotFound    = errors.New("surface resource not found")
	ErrSurfaceForbidden   = errors.New("surface request forbidden")
	ErrSurfaceUnavailable = errors.New("surface is unavailable")
)

func registerSurfaceRoutes(router *gin.Engine, deps Dependencies) {
	router.GET("/api/v1/workspaces/:workspaceId/notifications", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || deps.Notifications == nil {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "NOTIFICATION_UNAVAILABLE", "notification.unavailable")
			}
			return
		}
		limit, valid := pageLimit(c.Query("limit"))
		if !valid {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		page, err := deps.Notifications.ListNotifications(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Query("cursor"), limit)
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, page)
	})
	router.POST("/api/v1/workspaces/:workspaceId/notifications/:notificationId/read", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || !requireCSRF(c) {
			return
		}
		if deps.Notifications == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "NOTIFICATION_UNAVAILABLE", "notification.unavailable")
			return
		}
		item, err := deps.Notifications.MarkNotificationRead(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Param("notificationId"))
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.GET("/api/v1/workspaces/:workspaceId/billing/usage", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || deps.Billing == nil {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "BILLING_UNAVAILABLE", "billing.unavailable")
			}
			return
		}
		fromDate, beforeDate, valid := usageDates(c.Query("fromDate"), c.Query("beforeDate"))
		if !valid {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		limit, valid := pageLimit(c.Query("limit"))
		if !valid {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		item, err := deps.Billing.ReadCreditUsage(c.Request.Context(), session.UserID, c.Param("workspaceId"), fromDate, beforeDate, c.Query("cursor"), limit)
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.GET("/api/v1/workspaces/:workspaceId/credits", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || deps.Credits == nil {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "CREDITS_UNAVAILABLE", "credits.unavailable")
			}
			return
		}
		limit, valid := pageLimit(c.Query("limit"))
		if !valid {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		item, err := deps.Credits.ReadCredits(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Query("cursor"), limit)
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.GET("/api/v1/workspaces/:workspaceId/subscription", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || deps.Subscription == nil {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "SUBSCRIPTION_UNAVAILABLE", "subscription.unavailable")
			}
			return
		}
		item, err := deps.Subscription.GetSubscription(c.Request.Context(), session.UserID, c.Param("workspaceId"))
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.GET("/api/v1/workspaces/:workspaceId/catalog/skills", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		reader, available := deps.Catalog.(CatalogListSurface)
		if !ok || !available {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "CATALOG_UNAVAILABLE", "catalog.unavailable")
			}
			return
		}
		limit, valid := pageLimit(c.Query("limit"))
		if !valid {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		item, err := reader.ListPublishedSkills(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Query("cursor"), limit)
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.GET("/api/v1/workspaces/:workspaceId/catalog/skills/:skillId", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || deps.Catalog == nil {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "CATALOG_UNAVAILABLE", "catalog.unavailable")
			}
			return
		}
		item, err := deps.Catalog.GetPublishedSkill(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Param("skillId"))
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
	router.GET("/api/v1/workspaces/:workspaceId/catalog/skill-versions/:versionId", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || deps.Catalog == nil {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "CATALOG_UNAVAILABLE", "catalog.unavailable")
			}
			return
		}
		item, err := deps.Catalog.GetPublishedSkillVersion(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Param("versionId"))
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.POST("/api/v1/workspaces/:workspaceId/ai/runs", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || !requireCSRF(c) {
			return
		}
		if deps.AIRuns == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "ai.unavailable")
			return
		}
		key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if key == "" {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		var input struct {
			Capability string          `json:"capability"`
			Provider   string          `json:"provider"`
			Credits    string          `json:"credits"`
			Input      json.RawMessage `json:"input"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		credits, err := strconv.ParseInt(strings.TrimSpace(input.Credits), 10, 64)
		if err != nil || credits <= 0 {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		item, err := deps.AIRuns.StartAIRun(c.Request.Context(), session.UserID, AIRunStartRequest{WorkspaceID: c.Param("workspaceId"), Capability: input.Capability, Provider: input.Provider, Credits: credits, IdempotencyKey: key, Input: input.Input})
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusAccepted, item)
	})
	router.GET("/api/v1/workspaces/:workspaceId/ai/runs/:runId", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || deps.AIRuns == nil {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "ai.unavailable")
			}
			return
		}
		item, err := deps.AIRuns.GetAIRun(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Param("runId"))
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
	router.GET("/api/v1/workspaces/:workspaceId/ai/runs", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		reader, available := deps.AIRuns.(AIRunListSurface)
		if !ok || !available {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "AI_UNAVAILABLE", "ai.unavailable")
			}
			return
		}
		limit, valid := pageLimit(c.Query("limit"))
		if !valid {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		item, err := reader.ListAIRuns(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Query("cursor"), limit)
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.POST("/api/v1/workspaces/:workspaceId/uploads", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || !requireCSRF(c) {
			return
		}
		if deps.Filevault == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "ASSET_VALIDATION_UNAVAILABLE", "filevault.unavailable")
			return
		}
		key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if key == "" {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		var input UploadInput
		if err := c.ShouldBindJSON(&input); err != nil {
			writeSurfaceError(c, ErrSurfaceInvalid)
			return
		}
		item, err := deps.Filevault.CreateUpload(c.Request.Context(), session.UserID, c.Param("workspaceId"), input, key)
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusCreated, item)
	})
	router.GET("/api/v1/workspaces/:workspaceId/uploads/:uploadId", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || deps.Filevault == nil {
			if ok {
				writeAPIError(c, http.StatusServiceUnavailable, "ASSET_VALIDATION_UNAVAILABLE", "filevault.unavailable")
			}
			return
		}
		item, err := deps.Filevault.GetUpload(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Param("uploadId"))
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
	router.PUT("/api/v1/workspaces/:workspaceId/uploads/:uploadId/content", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || !requireCSRF(c) {
			return
		}
		if deps.Filevault == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "ASSET_VALIDATION_UNAVAILABLE", "filevault.unavailable")
			return
		}
		item, err := deps.Filevault.PutUpload(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Param("uploadId"), c.Request.Body)
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
	router.POST("/api/v1/workspaces/:workspaceId/uploads/:uploadId/complete", func(c *gin.Context) {
		session, ok := authorizedWorkspaceSession(c, deps, c.Param("workspaceId"))
		if !ok || !requireCSRF(c) {
			return
		}
		if deps.Filevault == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "ASSET_VALIDATION_UNAVAILABLE", "filevault.unavailable")
			return
		}
		item, err := deps.Filevault.CompleteUpload(c.Request.Context(), session.UserID, c.Param("workspaceId"), c.Param("uploadId"))
		if err != nil {
			writeSurfaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
}

func authorizedWorkspaceSession(c *gin.Context, deps Dependencies, workspaceID string) (identityusecase.AuthenticatedSession, bool) {
	session, ok := userSession(c, deps)
	if !ok || !requireWorkspace(c, deps.Workspace) {
		return session, false
	}
	if _, err := deps.Workspace.GetWorkspace(session.UserID, workspaceID); err != nil {
		writeWorkspaceError(c, err)
		return session, false
	}
	return session, true
}

func usageDates(from, before string) (string, string, bool) {
	if from == "" && before == "" {
		now := time.Now().UTC()
		from = now.Format("2006-01") + "-01"
		before = now.AddDate(0, 1, 0).Format("2006-01") + "-01"
	}
	if from == "" || before == "" {
		return "", "", false
	}
	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		return "", "", false
	}
	end, err := time.Parse("2006-01-02", before)
	if err != nil || !end.After(start) || end.Sub(start) > 366*24*time.Hour {
		return "", "", false
	}
	return from, before, true
}

func writeSurfaceError(c *gin.Context, err error) {
	status, code, messageKey := http.StatusInternalServerError, "SURFACE_UNAVAILABLE", "surface.unavailable"
	switch {
	case errors.Is(err, workspace.ErrInvalid), errors.Is(err, ErrSurfaceInvalid):
		status, code, messageKey = http.StatusBadRequest, "INVALID_REQUEST", "request.invalid"
	case errors.Is(err, workspace.ErrUnauthenticated):
		status, code, messageKey = http.StatusUnauthorized, "AUTH_REQUIRED", "auth.required"
	case errors.Is(err, workspace.ErrForbidden), errors.Is(err, ErrSurfaceForbidden):
		status, code, messageKey = http.StatusForbidden, "FORBIDDEN", "request.forbidden"
	case errors.Is(err, workspace.ErrWorkspaceRestricted):
		status, code, messageKey = http.StatusForbidden, "WORKSPACE_RESTRICTED", "workspace.restricted"
	case errors.Is(err, workspace.ErrNotFound), errors.Is(err, ErrSurfaceNotFound):
		status, code, messageKey = http.StatusNotFound, "NOT_FOUND", "resource.notFound"
	case errors.Is(err, workspace.ErrConflict), errors.Is(err, ErrSurfaceConflict):
		status, code, messageKey = http.StatusConflict, "CONFLICT", "request.conflict"
	case errors.Is(err, ErrSurfaceUnavailable):
		status, code, messageKey = http.StatusServiceUnavailable, "ASSET_VALIDATION_UNAVAILABLE", "filevault.unavailable"
	}
	writeAPIError(c, status, code, messageKey)
}
