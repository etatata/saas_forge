package user

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"saasforge.local/backend/internal/content"
)

type ContentPublicSurface interface {
	ListPublishedContent(context.Context, string, string) ([]map[string]any, error)
	GetPublishedContent(context.Context, string, string, string) (map[string]any, error)
}

func registerPublicContentRoutes(router *gin.Engine, deps Dependencies) {
	read := func(c *gin.Context) (string, string, bool) {
		kind, locale, status := c.Query("kind"), c.Query("locale"), c.Query("status")
		if status == "" {
			status = "published"
		}
		if (kind != "blog_post" && kind != "documentation") || (locale != "zh-CN" && locale != "en-US") || status != "published" {
			writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
			return "", "", false
		}
		return kind, locale, true
	}
	router.GET("/api/v1/content", func(c *gin.Context) {
		kind, locale, ok := read(c)
		if !ok {
			return
		}
		if deps.Content == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "CONTENT_UNAVAILABLE", "content.unavailable")
			return
		}
		entries, err := deps.Content.ListPublishedContent(c.Request.Context(), kind, locale)
		if err != nil {
			writePublicContentError(c, err)
			return
		}
		publicContentCache(c)
		c.JSON(http.StatusOK, entries)
	})
	router.GET("/api/v1/content/:slug", func(c *gin.Context) {
		kind, locale, ok := read(c)
		if !ok {
			return
		}
		if c.Param("slug") == "" {
			writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "request.invalid")
			return
		}
		if deps.Content == nil {
			writeAPIError(c, http.StatusServiceUnavailable, "CONTENT_UNAVAILABLE", "content.unavailable")
			return
		}
		entry, err := deps.Content.GetPublishedContent(c.Request.Context(), kind, locale, c.Param("slug"))
		if err != nil {
			writePublicContentError(c, err)
			return
		}
		publicContentCache(c)
		c.JSON(http.StatusOK, entry)
	})
}

func writePublicContentError(c *gin.Context, err error) {
	if errors.Is(err, content.ErrNotFound) {
		writeAPIError(c, http.StatusNotFound, "NOT_FOUND", "resource.notFound")
		return
	}
	writeAPIError(c, http.StatusInternalServerError, "CONTENT_UNAVAILABLE", "content.unavailable")
}

func publicContentCache(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=60, stale-while-revalidate=300")
}
