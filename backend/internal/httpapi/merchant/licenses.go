package merchant

import (
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"errors"
	"github.com/gin-gonic/gin"
	"strconv"
	"time"
)

func registerAssetLicenses(g *gin.RouterGroup, s *assets.Service) {
	failure := func(c *gin.Context, err error) {
		var blocked *assets.LicenseBlockedError
		switch {
		case errors.As(err, &blocked):
			protocol.SetErrorCode(c, "LICENSE_BLOCKED")
			c.JSON(409, gin.H{"code": "LICENSE_BLOCKED", "messageKey": "license.blocked", "params": gin.H{}, "details": blocked.Items, "requestId": c.GetString("request_id")})
		case errors.Is(err, assets.ErrUnavailable):
			protocol.PublicError(c, 503, "ASSET_VALIDATION_UNAVAILABLE", "asset.validationUnavailable")
		default:
			protocol.IdentityError(c, err)
		}
	}
	g.POST("/:wid/asset-licenses", func(c *gin.Context) {
		var in assets.LicenseInput
		if !protocol.Decode(c, &in) {
			return
		}
		license, e := s.CreateLicense(c.Request.Context(), workspaceSession(c), c.Param("wid"), in, idempotencyKeys(c)...)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, license)
	})
	g.GET("/:wid/asset-licenses", func(c *gin.Context) {
		items, e := s.ListLicenses(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("subjectType"), c.Query("subjectId"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, gin.H{"items": items})
	})
	g.POST("/:wid/asset-licenses/:lid/revoke", func(c *gin.Context) {
		if e := s.RevokeLicense(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("lid")); e != nil {
			failure(c, e)
			return
		}
		c.Status(204)
	})
	g.POST("/:wid/asset-licenses/:lid/check", func(c *gin.Context) {
		var in struct{ Purpose, Region, At string }
		if !protocol.Decode(c, &in) {
			return
		}
		at := time.Now().UTC()
		if in.At != "" {
			var e error
			at, e = time.Parse(time.RFC3339, in.At)
			if e != nil {
				failure(c, identity.ErrInvalid)
				return
			}
		}
		if e := s.CheckLicense(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("lid"), in.Purpose, in.Region, at); e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, gin.H{"allowed": true})
	})

	g.GET("/:wid/characters", func(c *gin.Context) {
		n, err := strconv.Atoi(c.DefaultQuery("limit", "50"))
		if err != nil || n < 1 || n > 100 {
			failure(c, identity.ErrInvalid)
			return
		}
		page, e := s.ListCharacters(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Query("q"), c.Query("cursor"), n)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, page)
	})
	g.POST("/:wid/characters", func(c *gin.Context) {
		var in assets.CharacterInput
		if !protocol.Decode(c, &in) {
			return
		}
		out, e := s.CreateCharacter(c.Request.Context(), workspaceSession(c), c.Param("wid"), in, idempotencyKeys(c)...)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, out)
	})
	g.GET("/:wid/characters/:cid", func(c *gin.Context) {
		out, e := s.GetCharacter(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("cid"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, out)
	})
	g.POST("/:wid/characters/:cid/versions", func(c *gin.Context) {
		var in assets.CharacterInput
		if !protocol.Decode(c, &in) {
			return
		}
		out, e := s.UpdateCharacter(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("cid"), in, idempotencyKeys(c)...)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, out)
	})
	g.GET("/:wid/characters/:cid/files/:fid/preview", func(c *gin.Context) {
		raw, mime, e := s.CharacterFilePreview(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("cid"), c.Param("fid"))
		if e != nil {
			failure(c, e)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Data(200, mime, raw)
	})

	g.GET("/:wid/projects/:project/licenses", func(c *gin.Context) {
		out, e := s.GetProjectLicenses(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"))
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, out)
	})
	g.POST("/:wid/projects/:project/license-requirements", func(c *gin.Context) {
		var in assets.LicenseRequirement
		if !protocol.Decode(c, &in) {
			return
		}
		out, e := s.AddProjectLicenseRequirement(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, out)
	})
	g.POST("/:wid/projects/:project/license-requirements/remove", func(c *gin.Context) {
		var in assets.LicenseRequirement
		if !protocol.Decode(c, &in) {
			return
		}
		out, e := s.RemoveProjectLicenseRequirement(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, out)
	})
	g.POST("/:wid/projects/:project/license-checks", func(c *gin.Context) {
		var in struct {
			ExpectedProjectRevision string `json:"expectedProjectRevision"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		out, e := s.RunProjectLicenseCheck(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), in.ExpectedProjectRevision)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(201, out)
	})
	g.POST("/:wid/projects/:project/license-checks/:check/confirm", func(c *gin.Context) {
		var in struct {
			ExpectedProjectRevision string `json:"expectedProjectRevision"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		out, e := s.ConfirmProjectLicenseCheck(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("check"), in.ExpectedProjectRevision)
		if e != nil {
			failure(c, e)
			return
		}
		c.JSON(200, out)
	})
}

func idempotencyKeys(c *gin.Context) []string {
	if key := c.GetHeader("Idempotency-Key"); key != "" {
		return []string{key}
	}
	return nil
}
