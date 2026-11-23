package merchant

import (
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
	"strconv"
)

func registerUploads(g *gin.RouterGroup, s *assets.Service) {
	available := func(c *gin.Context) bool {
		if s == nil {
			protocol.PublicError(c, 503, "ASSET_VALIDATION_UNAVAILABLE", "asset.validationUnavailable")
			return false
		}
		return true
	}
	failure := func(c *gin.Context, e error) {
		if errors.Is(e, assets.ErrUnavailable) {
			protocol.PublicError(c, 503, "ASSET_VALIDATION_UNAVAILABLE", "asset.validationUnavailable")
		} else {
			protocol.IdentityError(c, e)
		}
	}
	g.GET("/:wid/assets", func(c *gin.Context) {
		if !available(c) {
			return
		}
		limit, parseErr := strconv.Atoi(c.DefaultQuery("limit", "50"))
		if parseErr != nil || limit < 1 || limit > 100 {
			failure(c, identity.ErrInvalid)
			return
		}
		kind := c.Query("kind")
		if kind != "" && kind != "image" && kind != "video" && kind != "audio" {
			failure(c, identity.ErrInvalid)
			return
		}
		state := c.Query("state")
		validState := map[string]bool{"awaiting_upload": true, "uploaded": true, "validating": true, "ready": true, "rejected": true}
		if state != "" && !validState[state] {
			failure(c, identity.ErrInvalid)
			return
		}
		contentType := ""
		if kind == "image" {
			contentType = "image/"
		} else if kind == "video" {
			contentType = "video/"
		} else if kind == "audio" {
			contentType = "audio/"
		}
		page, e := s.ListPage(c.Request.Context(), workspaceSession(c), c.Param("wid"), assets.AssetFilter{Cursor: c.Query("cursor"), State: state, Tag: c.Query("tag"), ContentType: contentType, Query: c.Query("q"), FolderID: c.Query("folderId"), Limit: limit})
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, page)
	})
	g.GET("/:wid/asset-folders", func(c *gin.Context) {
		if !available(c) {
			return
		}
		folders, e := s.ListFolders(c.Request.Context(), workspaceSession(c), c.Param("wid"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, folders)
	})
	g.POST("/:wid/asset-folders", func(c *gin.Context) {
		if !available(c) {
			return
		}
		var in struct {
			Name string `json:"name"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		f, e := s.CreateFolder(c.Request.Context(), workspaceSession(c), c.Param("wid"), in.Name, c.GetHeader("Idempotency-Key"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, f)
	})
	g.PATCH("/:wid/uploads/:upload/organization", func(c *gin.Context) {
		if !available(c) {
			return
		}
		var in struct {
			Expected string   `json:"expectedRevision"`
			Folder   *string  `json:"folderId"`
			Tags     []string `json:"tags"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		folder := ""
		if in.Folder != nil {
			folder = *in.Folder
		}
		rev, e := strconv.ParseInt(in.Expected, 10, 64)
		if e != nil {
			failure(c, identity.ErrInvalid)
			return
		}
		u, e := s.Organize(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("upload"), rev, folder, in.Tags)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, u)
	})
	g.POST("/:wid/uploads/:upload/purpose", func(c *gin.Context) {
		if !available(c) {
			return
		}
		var in struct {
			Purpose string `json:"purpose"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		if e := s.SelectPurpose(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("upload"), in.Purpose); e != nil {
			failure(c, e)
			return
		}
		u, e := s.Get(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("upload"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, u)
	})
	g.GET("/:wid/uploads/:upload/preview", func(c *gin.Context) {
		if !available(c) {
			return
		}
		raw, mime, e := s.Preview(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("upload"), c.Query("versionId"))
		if e != nil {
			failure(c, e)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(200, mime, raw)
	})
	g.POST("/:wid/uploads", func(c *gin.Context) {
		if !available(c) {
			return
		}
		var input assets.Input
		if !protocol.Decode(c, &input) {
			return
		}
		u, e := s.Create(c.Request.Context(), workspaceSession(c), c.Param("wid"), input, c.GetHeader("Idempotency-Key"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, u)
	})
	g.GET("/:wid/uploads/:upload", func(c *gin.Context) {
		if !available(c) {
			return
		}
		u, e := s.Get(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("upload"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, u)
	})
	g.PUT("/:wid/uploads/:upload/content", func(c *gin.Context) {
		if !available(c) {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, assets.MaxBytes+1)
		u, e := s.Put(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("upload"), c.Request.Body)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, u)
	})
	g.POST("/:wid/uploads/:upload/complete", func(c *gin.Context) {
		if !available(c) {
			return
		}
		u, e := s.Complete(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("upload"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, u)
	})
	g.POST("/:wid/uploads/:upload/retry", func(c *gin.Context) {
		if !available(c) {
			return
		}
		u, e := s.RetryRejected(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("upload"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, u)
	})
}
