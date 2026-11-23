package admin

import (
	"bytes"
	"encoding/base64"
	"strconv"

	"dianying.local/backend/internal/assets"
	assetsperms "dianying.local/backend/internal/assets/permissions"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/platformconfig"
	"github.com/gin-gonic/gin"
)

func registerAdminSystemAssets(r *gin.Engine, auth *identity.Service, library *assets.SystemLibrary) {
	g := r.Group("/api/v1/admin", middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	session := func(c *gin.Context) identity.Session { return c.MustGet("adminSession").(identity.Session) }
	g.GET("/system-assets", func(c *gin.Context) {
		var out []assets.PlatformSystemAsset
		out, err := library.ForAdmin(session(c), assetsperms.ContentRead).List(c.Request.Context())
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, gin.H{"items": out})
	})
	g.POST("/system-assets/import", func(c *gin.Context) {
		var in struct {
			Name        string                  `json:"name"`
			Kind        string                  `json:"kind"`
			ContentType string                  `json:"contentType"`
			RightsBasis string                  `json:"rightsBasis"`
			EvidenceRef string                  `json:"evidenceRef"`
			Scope       assets.SystemAssetScope `json:"scope"`
			Raw         string                  `json:"base64"`
		}
		if !protocol.DecodeLimited(c, &in, 48<<20) {
			return
		}
		raw, err := base64.StdEncoding.DecodeString(in.Raw)
		if err != nil {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		var out assets.PlatformSystemAsset
		input := assets.SystemAssetImport{Name: in.Name, Kind: in.Kind, ContentType: in.ContentType, RightsBasis: in.RightsBasis, EvidenceRef: in.EvidenceRef, Scope: in.Scope}
		out, err = library.ForAdmin(session(c), assetsperms.ContentConfigure).Import(c.Request.Context(), input, bytes.NewReader(raw))
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(201, out)
	})
	g.POST("/system-assets/:id/archive", func(c *gin.Context) {
		var in struct {
			Reason string `json:"reason"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		var out assets.PlatformSystemAsset
		out, err := library.ForAdmin(session(c), assetsperms.ContentPublish).Archive(c.Request.Context(), c.Param("id"), in.Reason)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.POST("/system-assets/:id/listing", func(c *gin.Context) {
		var in struct {
			Listed    bool   `json:"listed"`
			SortOrder int    `json:"sortOrder"`
			Reason    string `json:"reason"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		var out assets.PlatformSystemAsset
		out, err := library.ForAdmin(session(c), assetsperms.ContentPublish).SetListing(c.Request.Context(), c.Param("id"), in.Listed, in.SortOrder, in.Reason)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, out)
	})
	g.POST("/system-assets/:id/versions", func(c *gin.Context) {
		var in assets.SystemAssetVersionDraft
		if !protocol.DecodeLimited(c, &in, 32<<10) {
			return
		}
		var version string
		version, err := library.ForAdmin(session(c), assetsperms.ContentConfigure).CreateVersion(c.Request.Context(), c.Param("id"), in)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(201, gin.H{"versionId": version})
	})
	g.POST("/system-assets/:id/versions/:version/publish", func(c *gin.Context) {
		var in struct {
			Reason string `json:"reason"`
		}
		if !protocol.Decode(c, &in) {
			return
		}
		var out assets.PlatformSystemAsset
		out, err := library.ForAdmin(session(c), assetsperms.ContentPublish).PublishVersion(c.Request.Context(), c.Param("id"), c.Param("version"), in.Reason)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, out)
	})
}

func registerAdminActivation(g *gin.RouterGroup, s *identity.Service) {
	g.POST("/activation/start", func(c *gin.Context) {
		var input struct {
			Token string `json:"token"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		result, err := s.StartAdminActivation(c.Request.Context(), input.Token)
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, result)
	})
	g.POST("/activation/complete", func(c *gin.Context) {
		var input struct {
			Token    string `json:"token"`
			Password string `json:"newPassword"`
			Code     string `json:"code"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		if err := s.CompleteAdminActivation(c.Request.Context(), input.Token, input.Password, input.Code, c.ClientIP()); err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.Status(204)
	})
}

// The console exposes account, restriction and platform catalog controls; it has no
// route that edits merchant assets or confirms quotes on a merchant's behalf.
func registerAdmin(r *gin.Engine, s *identity.Service, catalogService *catalog.Service, parameters platformconfig.Operations) {
	g := r.Group("/api/v1/admin", middleware.BrowserPolicy(s, identity.Admin), middleware.RequireSession(s, identity.Admin, "adminSession"))
	session := func(c *gin.Context) identity.Session { return c.MustGet("adminSession").(identity.Session) }
	limit := func(c *gin.Context) (int, bool) {
		n, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
		if err != nil {
			protocol.IdentityError(c, identity.ErrInvalid)
			return 0, false
		}
		return n, true
	}
	respond := func(c *gin.Context, status int, value any, err error) {
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(status, value)
	}
	type reasonInput struct {
		Reason string `json:"reason"`
	}
	withReason := func(run func(*gin.Context, string) (any, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			var input reasonInput
			if !protocol.Decode(c, &input) {
				return
			}
			value, err := run(c, input.Reason)
			respond(c, 200, value, err)
		}
	}

	g.GET("/admins", func(c *gin.Context) {
		n, ok := limit(c)
		if !ok {
			return
		}
		page, err := s.ListAdmins(c.Request.Context(), session(c), c.Query("cursor"), n)
		respond(c, 200, page, err)
	})
	g.POST("/admins", func(c *gin.Context) {
		var input struct {
			Email       string   `json:"email"`
			Permissions []string `json:"permissions"`
			Reason      string   `json:"reason"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		account, err := s.ProvisionAdminAccount(c.Request.Context(), session(c), input.Email, input.Permissions, input.Reason)
		respond(c, 201, account, err)
	})
	g.GET("/admins/:id", func(c *gin.Context) {
		detail, err := s.GetAdmin(c.Request.Context(), session(c), c.Param("id"))
		respond(c, 200, detail, err)
	})
	g.POST("/admins/:id/permissions", func(c *gin.Context) {
		var input struct {
			Permissions []string `json:"permissions"`
			Reason      string   `json:"reason"`
		}
		if !protocol.Decode(c, &input) {
			return
		}
		account, err := s.SetAdminPermissions(c.Request.Context(), session(c), c.Param("id"), input.Permissions, input.Reason)
		respond(c, 200, account, err)
	})
	g.POST("/admins/:id/disable", withReason(func(c *gin.Context, reason string) (any, error) {
		return s.SetAdminStatus(c.Request.Context(), session(c), c.Param("id"), true, reason)
	}))
	g.POST("/admins/:id/restore", withReason(func(c *gin.Context, reason string) (any, error) {
		return s.SetAdminStatus(c.Request.Context(), session(c), c.Param("id"), false, reason)
	}))
	g.POST("/admins/:id/activation", withReason(func(c *gin.Context, reason string) (any, error) {
		return s.ResendAdminActivation(c.Request.Context(), session(c), c.Param("id"), reason)
	}))

	g.GET("/merchant-users", func(c *gin.Context) {
		n, ok := limit(c)
		if !ok {
			return
		}
		page, err := s.ListMerchantUsers(c.Request.Context(), session(c), c.Query("q"), c.Query("cursor"), n)
		respond(c, 200, page, err)
	})
	g.GET("/merchant-users/:id", func(c *gin.Context) {
		detail, err := s.GetMerchantUser(c.Request.Context(), session(c), c.Param("id"))
		respond(c, 200, detail, err)
	})
	g.POST("/merchant-users/:id/disable", withReason(func(c *gin.Context, reason string) (any, error) {
		return s.SetMerchantUserStatus(c.Request.Context(), session(c), c.Param("id"), true, reason)
	}))
	g.POST("/merchant-users/:id/restore", withReason(func(c *gin.Context, reason string) (any, error) {
		return s.SetMerchantUserStatus(c.Request.Context(), session(c), c.Param("id"), false, reason)
	}))

	g.GET("/workspaces", func(c *gin.Context) {
		n, ok := limit(c)
		if !ok {
			return
		}
		page, err := s.ListAdminWorkspaces(c.Request.Context(), session(c), c.Query("q"), c.Query("cursor"), n)
		respond(c, 200, page, err)
	})
	g.GET("/workspaces/:id", func(c *gin.Context) {
		detail, err := s.GetAdminWorkspace(c.Request.Context(), session(c), c.Param("id"))
		respond(c, 200, detail, err)
	})
	g.POST("/workspaces/:id/restrict", withReason(func(c *gin.Context, reason string) (any, error) {
		return s.SetWorkspaceRestriction(c.Request.Context(), session(c), c.Param("id"), true, reason)
	}))
	g.POST("/workspaces/:id/unrestrict", withReason(func(c *gin.Context, reason string) (any, error) {
		return s.SetWorkspaceRestriction(c.Request.Context(), session(c), c.Param("id"), false, reason)
	}))
	if catalogService != nil {
		registerAdminCatalog(g, catalogService, session)
	}
	registerAdminParameters(g, parameters, session, func(c *gin.Context, status int, value any, err error) {
		if err != nil {
			protocol.CatalogError(c, err)
			return
		}
		c.JSON(status, value)
	})
}
