package user

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	"saasforge.local/backend/internal/workspace"
)

// WorkspaceSurface is the user-facing capability boundary. It receives an
// already authenticated user id so workspace authorization remains inside the
// canonical persistence adapter.
type WorkspaceSurface interface {
	EnsureWorkspace(string) (workspace.Workspace, error)
	SetDefaultWorkspace(string, string) (workspace.Workspace, error)
	ListWorkspaces(string, string, int) (workspace.WorkspacePage, error)
	CreateWorkspace(string, string, string) (workspace.WorkspaceCreation, error)
	GetWorkspace(string, string) (workspace.Workspace, error)
	RenameWorkspace(string, string, string, string) (workspace.Workspace, error)
	ListTeamMembers(string, string, string, string, int) (workspace.TeamMembersPage, error)
	UpdateTeamMember(string, string, string, string, string) (workspace.TeamMember, error)
	RemoveTeamMember(string, string, string, string) error
	ListTeamInvitations(string, string, string, int) (workspace.TeamInvitationsPage, error)
	IssueTeamInvitation(string, string, string, string, string) (workspace.RegistrationInvitation, error)
	RevokeTeamInvitation(string, string, string) error
	PreviewTeamInvitation(string) (workspace.WorkspaceInvitationPreview, error)
	AcceptTeamInvitation(string, string, string) (workspace.WorkspaceEntry, error)
}

type workspaceRequest struct {
	Name string `json:"name"`
}

type workspaceRenameRequest struct {
	Name             string `json:"name"`
	ExpectedRevision string `json:"expectedRevision"`
}

type teamRoleRequest struct {
	Role             string `json:"role"`
	ExpectedRevision string `json:"expectedRevision"`
}

type teamRevisionRequest struct {
	ExpectedRevision string `json:"expectedRevision"`
}

type teamInviteRequest struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

type invitationTokenRequest struct {
	Token string `json:"token"`
}

func registerWorkspaceRoutes(router *gin.Engine, deps Dependencies) {
	router.GET("/api/v1/auth/session", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok {
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, gin.H{
			"userId":            session.UserID,
			"identityDomain":    "user",
			"email":             session.Email,
			"permissions":       []string{},
			"expiresAt":         session.ExpiresAt,
			"reauthenticatedAt": nil,
		})
	})
	router.GET("/api/v1/auth/csrf", func(c *gin.Context) {
		token := randomCSRFToken()
		http.SetCookie(c.Writer, &http.Cookie{Name: "saasforge_csrf", Value: token, Path: "/", Secure: deps.CookieSecure, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: time.Now().Add(30 * time.Minute)})
		noStore(c)
		c.JSON(http.StatusOK, gin.H{"csrfToken": token})
	})

	router.GET("/api/v1/workspaces", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) {
			return
		}
		limit, valid := pageLimit(c.Query("limit"))
		if !valid {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		page, err := deps.Workspace.ListWorkspaces(session.UserID, c.Query("cursor"), limit)
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, page)
	})
	router.POST("/api/v1/workspaces", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) || !requireCSRF(c) {
			return
		}
		var input workspaceRequest
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		key := c.GetHeader("Idempotency-Key")
		if key == "" {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		created, err := deps.Workspace.CreateWorkspace(session.UserID, input.Name, key)
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusCreated, created)
	})
	router.POST("/api/v1/workspaces/ensure", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) || !requireCSRF(c) {
			return
		}
		item, err := deps.Workspace.EnsureWorkspace(session.UserID)
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
	router.POST("/api/v1/workspaces/default", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) || !requireCSRF(c) {
			return
		}
		var input struct {
			WorkspaceID string `json:"workspaceId" binding:"required,uuid"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		item, err := deps.Workspace.SetDefaultWorkspace(session.UserID, input.WorkspaceID)
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
	router.GET("/api/v1/workspaces/:workspaceId", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) {
			return
		}
		item, err := deps.Workspace.GetWorkspace(session.UserID, c.Param("workspaceId"))
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
	router.PATCH("/api/v1/workspaces/:workspaceId", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) || !requireCSRF(c) {
			return
		}
		var input workspaceRenameRequest
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		item, err := deps.Workspace.RenameWorkspace(session.UserID, c.Param("workspaceId"), input.Name, input.ExpectedRevision)
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.GET("/api/v1/workspaces/:workspaceId/members", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) {
			return
		}
		limit, valid := pageLimit(c.Query("limit"))
		if !valid {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		page, err := deps.Workspace.ListTeamMembers(session.UserID, c.Param("workspaceId"), c.Query("q"), c.Query("cursor"), limit)
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, page)
	})
	router.PATCH("/api/v1/workspaces/:workspaceId/members/:memberUserId", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) || !requireCSRF(c) {
			return
		}
		var input teamRoleRequest
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		item, err := deps.Workspace.UpdateTeamMember(session.UserID, c.Param("workspaceId"), c.Param("memberUserId"), input.Role, input.ExpectedRevision)
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
	router.DELETE("/api/v1/workspaces/:workspaceId/members/:memberUserId", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) || !requireCSRF(c) {
			return
		}
		var input teamRevisionRequest
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		if err := deps.Workspace.RemoveTeamMember(session.UserID, c.Param("workspaceId"), c.Param("memberUserId"), input.ExpectedRevision); err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.Status(http.StatusNoContent)
	})

	router.GET("/api/v1/workspaces/:workspaceId/invitations", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) {
			return
		}
		limit, valid := pageLimit(c.Query("limit"))
		if !valid {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		page, err := deps.Workspace.ListTeamInvitations(session.UserID, c.Param("workspaceId"), c.Query("cursor"), limit)
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, page)
	})
	router.POST("/api/v1/workspaces/:workspaceId/invitations", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) || !requireCSRF(c) {
			return
		}
		var input teamInviteRequest
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil || c.GetHeader("Idempotency-Key") == "" {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		item, err := deps.Workspace.IssueTeamInvitation(session.UserID, c.Param("workspaceId"), input.Email, input.Role, c.GetHeader("Idempotency-Key"))
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusCreated, item)
	})
	router.DELETE("/api/v1/workspaces/:workspaceId/invitations/:invitationId", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) || !requireCSRF(c) {
			return
		}
		if err := deps.Workspace.RevokeTeamInvitation(session.UserID, c.Param("workspaceId"), c.Param("invitationId")); err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.Status(http.StatusNoContent)
	})
	router.POST("/api/v1/auth/invitations/preview", func(c *gin.Context) {
		if !requireCSRF(c) {
			return
		}
		var input invitationTokenRequest
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		if deps.Workspace == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "WORKSPACE_UNAVAILABLE", "workspace.unavailable")
			return
		}
		item, err := deps.Workspace.PreviewTeamInvitation(input.Token)
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
	router.POST("/api/v1/auth/invitations/accept", func(c *gin.Context) {
		session, ok := userSession(c, deps)
		if !ok || !requireWorkspace(c, deps.Workspace) || !requireCSRF(c) {
			return
		}
		var input invitationTokenRequest
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil || c.GetHeader("Idempotency-Key") == "" {
			writeWorkspaceError(c, workspace.ErrInvalid)
			return
		}
		item, err := deps.Workspace.AcceptTeamInvitation(session.UserID, input.Token, c.GetHeader("Idempotency-Key"))
		if err != nil {
			writeWorkspaceError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})
}

func (d Dependencies) sessionAuthenticator() identityusecase.SessionAuthenticator {
	if d.SessionAuth != nil {
		return d.SessionAuth
	}
	if auth, ok := d.Identity.(identityusecase.SessionAuthenticator); ok {
		return auth
	}
	return nil
}

func userSession(c *gin.Context, deps Dependencies) (identityusecase.AuthenticatedSession, bool) {
	auth := deps.sessionAuthenticator()
	if auth == nil {
		writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
		return identityusecase.AuthenticatedSession{}, false
	}
	cookie, err := c.Request.Cookie("saasforge_session")
	if err != nil || cookie.Value == "" {
		writeAPIError(c, http.StatusUnauthorized, "AUTH_REQUIRED", "auth.required")
		return identityusecase.AuthenticatedSession{}, false
	}
	session, err := auth.AuthenticateSession(c.Request.Context(), cookie.Value)
	if err != nil {
		if errors.Is(err, identityusecase.ErrInvalidCredentials) {
			writeAPIError(c, http.StatusUnauthorized, "AUTH_REQUIRED", "auth.required")
		} else {
			writeAPIError(c, http.StatusServiceUnavailable, "IDENTITY_UNAVAILABLE", "identity.unavailable")
		}
		return identityusecase.AuthenticatedSession{}, false
	}
	return session, true
}

func requireWorkspace(c *gin.Context, service WorkspaceSurface) bool {
	if service != nil {
		return true
	}
	writeAPIError(c, http.StatusServiceUnavailable, "WORKSPACE_UNAVAILABLE", "workspace.unavailable")
	return false
}

func requireCSRF(c *gin.Context) bool {
	if !requireTrustedOrigin(c) {
		return false
	}
	cookie, err := c.Request.Cookie("saasforge_csrf")
	header := c.GetHeader("X-CSRF-Token")
	if err != nil || cookie.Value == "" || header == "" || len(cookie.Value) != len(header) || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(header)) != 1 {
		writeAPIError(c, http.StatusForbidden, "CSRF_REQUIRED", "csrf.required")
		return false
	}
	return true
}

func requireTrustedOrigin(c *gin.Context) bool {
	origin := strings.TrimSpace(c.GetHeader("Origin"))
	if origin == "" {
		origin = strings.TrimSpace(c.GetHeader("Referer"))
	}
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	configuredOrigin := strings.TrimSpace(c.GetString("user_trusted_origin"))
	if configuredOrigin != "" {
		configured, configuredErr := url.Parse(configuredOrigin)
		if configuredErr != nil || configured.Scheme == "" || configured.Host == "" || parsed.Scheme != configured.Scheme || parsed.Host != configured.Host {
			writeAPIError(c, http.StatusForbidden, "ORIGIN_REJECTED", "origin.rejected")
			return false
		}
		return true
	}
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.Host != c.Request.Host {
		writeAPIError(c, http.StatusForbidden, "ORIGIN_REJECTED", "origin.rejected")
		return false
	}
	return true
}

func randomCSRFToken() string {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("secure random unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

func pageLimit(raw string) (int, bool) {
	if raw == "" {
		return 20, true
	}
	value, err := strconv.Atoi(raw)
	return value, err == nil && value >= 1 && value <= 100
}

func writeWorkspaceError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	code, messageKey := "WORKSPACE_UNAVAILABLE", "workspace.unavailable"
	switch {
	case errors.Is(err, workspace.ErrInvalid):
		status, code, messageKey = http.StatusBadRequest, "INVALID_REQUEST", "request.invalid"
	case errors.Is(err, workspace.ErrUnauthenticated):
		status, code, messageKey = http.StatusUnauthorized, "AUTH_REQUIRED", "auth.required"
	case errors.Is(err, workspace.ErrForbidden):
		status, code, messageKey = http.StatusForbidden, "FORBIDDEN", "request.forbidden"
	case errors.Is(err, workspace.ErrWorkspaceRestricted):
		status, code, messageKey = http.StatusForbidden, "WORKSPACE_RESTRICTED", "workspace.restricted"
	case errors.Is(err, workspace.ErrNotFound):
		status, code, messageKey = http.StatusNotFound, "NOT_FOUND", "resource.notFound"
	case errors.Is(err, workspace.ErrConflict), errors.Is(err, workspace.ErrLastOwner):
		status, code, messageKey = http.StatusConflict, "CONFLICT", "request.conflict"
	}
	writeAPIError(c, status, code, messageKey)
}

func writeAPIError(c *gin.Context, status int, code, messageKey string) {
	requestID := c.GetString("request_id")
	if requestID == "" {
		requestID = c.GetHeader("X-Request-ID")
	}
	if requestID == "" {
		requestID = randomCSRFToken()
	}
	c.Header("X-Request-ID", requestID)
	c.JSON(status, gin.H{
		"code": code, "messageKey": messageKey, "params": map[string]any{},
		"details": []any{}, "requestId": requestID,
	})
}

func noStore(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
}
