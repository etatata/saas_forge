package platformruntime

import (
	adminusecase "dianying.local/backend/internal/admin/usecase"
	"dianying.local/backend/internal/ai/catalog"
	"dianying.local/backend/internal/ai/provider"
	"dianying.local/backend/internal/content"
	"dianying.local/backend/internal/credits"
	identityusecase "dianying.local/backend/internal/identity/usecase"
	"dianying.local/backend/internal/notification"
	"dianying.local/backend/internal/subscription/usecase"
)

type Modules struct {
	Identity      *identityusecase.AuthService
	Subscription  *usecase.Service
	Credits       *credits.Ledger
	AIProviders   *provider.Registry
	AICatalog     catalog.Catalog
	Notifications *notification.Outbox
	Content       *content.Service
	AdminConfig   *adminusecase.ConfigService
}

func NewModules() Modules {
	return Modules{
		Identity: identityusecase.NewAuthService(), Subscription: usecase.NewService(), Credits: credits.NewLedger(),
		AIProviders: provider.NewRegistry(provider.OpenRouter(), provider.Replicate(), provider.FalAI()), AICatalog: catalog.DefaultCatalog(),
		Notifications: &notification.Outbox{}, Content: content.NewService(), AdminConfig: adminusecase.NewConfigService(),
	}
}
