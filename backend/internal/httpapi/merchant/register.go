package merchant

import (
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workspace"
	"github.com/gin-gonic/gin"
)

func Register(r *gin.Engine, identityService *identity.Service, assetService *assets.Service, catalogService *catalog.Service, creative *creation.Service, workspaces func(identity.Session) *workspace.Service) {
	registerAuth(r, identityService)
	registerWorkspaces(r, identityService, assetService, catalogService, creative, workspaces)
}
