package admin

import (
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/platformconfig"
	"github.com/gin-gonic/gin"
)

func Register(r *gin.Engine, identityService *identity.Service, catalogService *catalog.Service, systemLibrary *assets.SystemLibrary, parameters platformconfig.Operations) {
	registerAuth(r, identityService)
	registerAdmin(r, identityService, catalogService, parameters)
	if systemLibrary != nil {
		registerAdminSystemAssets(r, identityService, systemLibrary)
	}
}
