package user

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

func registerProfileRoutes(router *gin.Engine, deps Dependencies) {
	router.GET("/api/v1/auth/profile", func(c *gin.Context) {
		token, ok := profileSessionToken(c, deps)
		if !ok {
			return
		}
		profile := deps.profilePort()
		if profile == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "PROFILE_UNAVAILABLE", "profile.unavailable")
			return
		}
		item, err := profile.GetProfile(c.Request.Context(), token)
		if err != nil {
			writeProfileError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.PATCH("/api/v1/auth/profile", func(c *gin.Context) {
		token, ok := profileSessionToken(c, deps)
		if !ok || !requireCSRF(c) {
			return
		}
		profile := deps.profilePort()
		if profile == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "PROFILE_UNAVAILABLE", "profile.unavailable")
			return
		}
		var input identityusecase.ProfileInput
		if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil {
			writeProfileError(c, identityusecase.ErrProfileInvalid)
			return
		}
		item, err := profile.UpdateProfile(c.Request.Context(), token, input)
		if err != nil {
			writeProfileError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.POST("/api/v1/auth/profile/avatar", func(c *gin.Context) {
		token, ok := profileSessionToken(c, deps)
		if !ok || !requireCSRF(c) {
			return
		}
		profile := deps.profilePort()
		if profile == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "PROFILE_UNAVAILABLE", "profile.unavailable")
			return
		}
		revision := c.GetHeader("X-Profile-Revision")
		if revision == "" {
			writeProfileError(c, identityusecase.ErrProfileInvalid)
			return
		}
		item, err := profile.UploadAvatar(c.Request.Context(), token, revision, c.Request.Body)
		if err != nil {
			writeProfileError(c, err)
			return
		}
		noStore(c)
		c.JSON(http.StatusOK, item)
	})

	router.GET("/api/v1/auth/profile/avatar/:version", func(c *gin.Context) {
		token, ok := profileSessionToken(c, deps)
		if !ok {
			return
		}
		profile := deps.profilePort()
		if profile == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "PROFILE_UNAVAILABLE", "profile.unavailable")
			return
		}
		data, err := profile.ReadAvatar(c.Request.Context(), token, c.Param("version"))
		if err != nil {
			writeProfileError(c, err)
			return
		}
		noStore(c)
		c.Data(http.StatusOK, "image/png", data)
	})
}

func (d Dependencies) profilePort() identityusecase.ProfilePort {
	if d.Profile != nil {
		return d.Profile
	}
	if profile, ok := d.Identity.(identityusecase.ProfilePort); ok {
		return profile
	}
	return nil
}

func profileSessionToken(c *gin.Context, deps Dependencies) (string, bool) {
	if _, ok := userSession(c, deps); !ok {
		return "", false
	}
	cookie, err := c.Request.Cookie("saasforge_session")
	if err != nil || cookie.Value == "" {
		writeAPIError(c, http.StatusUnauthorized, "AUTH_REQUIRED", "auth.required")
		return "", false
	}
	return cookie.Value, true
}

func writeProfileError(c *gin.Context, err error) {
	status, code, messageKey := http.StatusInternalServerError, "PROFILE_UNAVAILABLE", "profile.unavailable"
	switch {
	case errors.Is(err, identityusecase.ErrInvalidCredentials):
		status, code, messageKey = http.StatusUnauthorized, "AUTH_REQUIRED", "auth.required"
	case errors.Is(err, identityusecase.ErrProfileInvalid):
		status, code, messageKey = http.StatusBadRequest, "INVALID_REQUEST", "request.invalid"
	case errors.Is(err, identityusecase.ErrProfileForbidden):
		status, code, messageKey = http.StatusForbidden, "FORBIDDEN", "request.forbidden"
	case errors.Is(err, identityusecase.ErrProfileNotFound):
		status, code, messageKey = http.StatusNotFound, "NOT_FOUND", "resource.notFound"
	case errors.Is(err, identityusecase.ErrConflict):
		status, code, messageKey = http.StatusConflict, "CONFLICT", "request.conflict"
	case errors.Is(err, identityusecase.ErrProfileAvatarUnavailable):
		status, code, messageKey = http.StatusServiceUnavailable, "PROFILE_AVATAR_UNAVAILABLE", "profile.avatarUnavailable"
	}
	writeAPIError(c, status, code, messageKey)
}
