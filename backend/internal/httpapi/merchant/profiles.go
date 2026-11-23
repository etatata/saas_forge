package merchant

import (
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"strconv"
)

func registerAssetProfiles(g *gin.RouterGroup, s *assets.Service) {
	failure := func(c *gin.Context, err error) {
		if err == assets.ErrUnavailable {
			protocol.PublicError(c, 503, "ASSET_VALIDATION_UNAVAILABLE", "asset.validationUnavailable")
		} else {
			protocol.IdentityError(c, err)
		}
	}
	g.GET("/:wid/reference-selection-check", func(c *gin.Context) {
		out, err := s.CheckReferenceSelection(c.Request.Context(), workspaceSession(c), c.Param("wid"), assets.ReferenceSelectionInput{Kind: c.Query("kind"), ID: c.Query("id"), VersionID: c.Query("versionId"), Purpose: c.Query("purpose"), Region: c.Query("region")})
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, out)
	})

	pageLimit := func(c *gin.Context) (int, bool) {
		n, err := strconv.Atoi(c.DefaultQuery("limit", "50"))
		if err != nil || n < 1 || n > 100 {
			failure(c, identity.ErrInvalid)
			return 0, false
		}
		return n, true
	}
	g.GET("/:wid/asset-profiles", func(c *gin.Context) {
		n, ok := pageLimit(c)
		if !ok {
			return
		}
		page, err := s.ListProfiles(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("kind"), c.Query("q"), c.Query("cursor"), n)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, page)
	})
	g.GET("/:wid/asset-profiles/:pid", func(c *gin.Context) {
		p, err := s.GetProfile(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("pid"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, p)
	})

	g.GET("/:wid/asset-profiles/:pid/versions", func(c *gin.Context) {
		n, ok := pageLimit(c)
		if !ok {
			return
		}
		page, err := s.ListProfileVersions(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("pid"), c.Query("cursor"), n)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, page)
	})
	g.GET("/:wid/projects/:project/profile-snapshots", func(c *gin.Context) {
		n, ok := pageLimit(c)
		if !ok {
			return
		}
		page, err := s.ListProfileSnapshots(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Query("cursor"), n)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, page)
	})
	g.GET("/:wid/asset-profiles/:pid/versions/:vid", func(c *gin.Context) {
		p, err := s.GetProfileVersion(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("pid"), c.Param("vid"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, p)
	})
	g.GET("/:wid/asset-profiles/:pid/versions/:vid/files/:fid/preview", func(c *gin.Context) {
		raw, mime, err := s.ProfileFilePreview(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("pid"), c.Param("vid"), c.Param("fid"))
		if err != nil {
			failure(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(200, mime, raw)
	})
	g.GET("/:wid/projects", func(c *gin.Context) {
		n, ok := pageLimit(c)
		if !ok {
			return
		}
		page, err := s.ListProfileProjects(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("q"), c.Query("cursor"), n)
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, page)
	})
	g.POST("/:wid/projects", func(c *gin.Context) {
		var in struct {
			Name string `json:"name"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		p, err := s.CreateProfileProject(c.Request.Context(), workspaceSession(c), c.Param("wid"), in.Name, c.GetHeader("Idempotency-Key"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(201, p)
	})
	g.GET("/:wid/projects/:project", func(c *gin.Context) {
		p, err := s.GetProfileProject(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, p)
	})
	g.GET("/:wid/projects/:project/profile-diff", func(c *gin.Context) {
		p, err := s.PreviewProfileAdoption(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Query("profileId"), c.Query("versionId"))
		if err != nil {
			failure(c, err)
			return
		}
		c.JSON(200, p)
	})
	g.POST("/:wid/asset-profiles", func(c *gin.Context) {
		var in struct{ Kind, Name string }
		if !protocol.Decode(c, &in) {
			return
		}
		p, e := s.CreateProfile(c.Request.Context(), workspaceSession(c), c.Param("wid"), in.Kind, in.Name, c.GetHeader("Idempotency-Key"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, p)
	})
	g.POST("/:wid/asset-profiles/:pid/versions", func(c *gin.Context) {
		var in assets.ProfileVersionInput
		// Contract text limits allow roughly 80 KiB of UTF-8; the domain caps data at 256 KiB.
		if !protocol.DecodeLimited(c, &in, 256<<10) {
			return
		}
		v, e := s.SaveProfileVersion(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("pid"), in, c.GetHeader("Idempotency-Key"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, v)
	})
	g.POST("/:wid/asset-snapshots", func(c *gin.Context) {
		var in assets.ProfileAdoptionInput
		if !protocol.Decode(c, &in) {
			return
		}
		snap, e := s.AdoptProfileVersion(c.Request.Context(), workspaceSession(c), c.Param("wid"), in, c.GetHeader("Idempotency-Key"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, snap)
	})
	g.GET("/:wid/asset-snapshots/:sid", func(c *gin.Context) {
		snap, e := s.GetSnapshot(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("sid"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, snap)
	})
}
