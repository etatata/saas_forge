package platformruntime

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	adminstore "saasforge.local/backend/internal/admin/store"
	adminusecase "saasforge.local/backend/internal/admin/usecase"
	"saasforge.local/backend/internal/ai/catalog"
	"saasforge.local/backend/internal/ai/provider"
	"saasforge.local/backend/internal/bootstrap"
	"saasforge.local/backend/internal/content"
	contentstore "saasforge.local/backend/internal/content/store"
	"saasforge.local/backend/internal/credits"
	creditsstore "saasforge.local/backend/internal/credits/store"
	"saasforge.local/backend/internal/filevault/port"
	filevaultstorage "saasforge.local/backend/internal/filevault/storage"
	filevaultstore "saasforge.local/backend/internal/filevault/store"
	"saasforge.local/backend/internal/identity"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	"saasforge.local/backend/internal/notification"
	notificationstore "saasforge.local/backend/internal/notification/store"
	paymentusecase "saasforge.local/backend/internal/payment/usecase"
	"saasforge.local/backend/internal/platformconfig"
	platformstore "saasforge.local/backend/internal/platformconfig/store"
	subscriptionstore "saasforge.local/backend/internal/subscription/store"
	"saasforge.local/backend/internal/subscription/usecase"
	workspacestore "saasforge.local/backend/internal/workspace/repository"
)

type Modules struct {
	Pool                  *pgxpool.Pool
	fileLocks             *pgxpool.Pool
	Identity              identityusecase.AuthPort
	AdminAuth             identity.AdminAuthService
	Profile               identityusecase.ProfilePort
	Workspace             *workspacestore.CanonicalStore
	OAuth                 identityusecase.OAuthExchangePort
	OAuthAuthorization    map[string]identityusecase.OAuthAuthorizationPort
	Subscription          *usecase.Service
	Credits               *credits.Ledger
	PostgresCredits       *creditsstore.Store
	AIProviders           *provider.Registry
	AICatalog             catalog.Catalog
	Notifications         *notification.Outbox
	PostgresNotifications *notificationstore.Store
	Mail                  func(context.Context, notification.Message) error
	ProjectFiles          func(port.ProjectConfig) (*filevaultstorage.ProjectBackend, error)
	R2                    port.Remote
	PostgresContent       *contentstore.Store
	PostgresPublicContent *contentstore.PublicStore
	PostgresAdmin         *adminstore.Store
	PostgresPayment       paymentusecase.Repository
	ProjectFileGate       port.ProjectGate
	PlatformConfig        platformconfig.Manager
	PaymentService        *paymentusecase.DurableService
	SubscriptionService   *usecase.DurableService
	SubscriptionProvider  usecase.SubscriptionProvider
	PaymentProvider       paymentusecase.Provider
	ProviderManager       adminusecase.ProviderManager
	PricePublisher        adminusecase.PricePublisher
	PaymentCallback       bootstrap.PaymentCallbackHandler
	AICallback            bootstrap.AICallbackHandler
	Content               *content.Service
	AdminConfig           *adminusecase.ConfigService
	UserNotifications     any
	UserBilling           credits.UsageReader
	UserCredits           credits.UsageReader
	UserSubscription      any
	UserCatalog           any
	UserAIRuns            any
	UserFilevault         any
}

func NewModules() Modules {
	return Modules{
		Identity: identityusecase.NewAuthService(), Subscription: usecase.NewService(), Credits: credits.NewLedger(),
		AIProviders: provider.NewRegistry(provider.OpenRouter(), provider.Replicate(), provider.FalAI()), AICatalog: catalog.DefaultCatalog(),
		Notifications: &notification.Outbox{}, Content: content.NewService(), AdminConfig: adminusecase.NewConfigService(),
	}
}

// NewPersistentModules builds the production dependency graph. In-memory
// implementations remain available only through NewModules for tests and
// local protocol fixtures.
func NewPersistentModules(pool *pgxpool.Pool) (Modules, error) {
	if pool == nil {
		return Modules{}, errors.New("persistent modules database is required")
	}
	components, err := bootstrap.Build(pool)
	if err != nil {
		return Modules{}, err
	}
	modules := NewModules()
	modules.Pool = pool
	modules.Identity = components.Identity
	modules.Profile = components.Profile
	workspaceStore := components.Workspace
	userOrigin := strings.TrimRight(strings.TrimSpace(os.Getenv("USER_ORIGIN")), "/")
	workspaceStore.SetInvitationDelivery(func(ctx context.Context, tx pgx.Tx, invitationID, email, token, workspaceID, role string, expires time.Time) error {
		payload := map[string]string{
			"token": token, "workspaceId": workspaceID, "role": role,
			"expiresAt": expires.UTC().Format(time.RFC3339Nano),
		}
		if userOrigin != "" {
			payload["joinURL"] = userOrigin + "/join?token=" + url.QueryEscape(token)
		}
		_, err := notificationstore.New(tx).Enqueue(ctx, notification.Message{
			ID: invitationID, Kind: "workspace_invitation", Locale: "zh-CN", Recipient: email,
			Payload: payload,
		})
		return err
	})
	modules.Workspace = workspaceStore
	modules.OAuth = components.OAuth
	modules.OAuthAuthorization = components.OAuthAuthorization
	modules.Subscription = nil
	modules.Credits = nil
	modules.PostgresCredits = components.Credits
	creditSurface := creditsstore.NewUsageReader(pool)
	modules.UserCredits = creditSurface
	modules.UserBilling = creditSurface
	modules.UserSubscription = userSubscriptionAdapter{reader: subscriptionstore.New(pool)}
	modules.UserCatalog = userCatalogAdapter{catalog: modules.AICatalog}
	modules.UserAIRuns = &userAIRunAdapter{pool: pool, credits: components.Credits}
	modules.PostgresNotifications = components.Notifications
	modules.Mail = components.Mail
	modules.ProjectFiles = components.ProjectFiles
	modules.R2 = components.R2
	modules.PostgresContent = components.Content
	modules.PostgresPublicContent = contentstore.NewPublic(pool)
	modules.PostgresAdmin = components.Admin
	modules.PostgresPayment = components.Payment
	configManager := platformstore.NewPostgresManager(pool, platformconfig.NewRegistry())
	if encoded := strings.TrimSpace(os.Getenv("PLATFORM_CONFIG_ENCRYPTION_KEY")); encoded != "" {
		key, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(key) != 32 {
			return Modules{}, fmt.Errorf("PLATFORM_CONFIG_ENCRYPTION_KEY must contain 32 bytes encoded in base64")
		}
		if err = configManager.ConfigureAI(key); err != nil {
			return Modules{}, err
		}
		err = configManager.ConfigureStorage(func(c port.ProjectConfig) (port.ProjectStore, error) { return components.ProjectFiles(c) }, key)
		if err != nil {
			return Modules{}, err
		}
	}
	configManager.SetAIProbe(func(ctx context.Context, ns, key string) error { return provider.ProbeCredential(ctx, ns, key, nil) })
	configManager.SetStorageInventory(filevaultstore.ProjectFilesExist)
	modules.PlatformConfig = configManager
	modules.AIProviders = provider.NewVersionedRegistry(func(ctx context.Context, key, model string, revision int64) (provider.Adapter, int64, error) {
		return configManager.ResolveAIProvider(ctx, key, model, revision)
	})
	modules.ProjectFileGate = configManager
	modules.PaymentService = components.PaymentService
	modules.SubscriptionService = components.Subscription
	modules.SubscriptionProvider = components.SubscriptionProvider
	modules.PaymentProvider = components.PaymentProvider
	modules.ProviderManager = components.ProviderManager
	modules.PricePublisher = components.PricePublisher
	modules.PaymentCallback = components.PaymentCallback
	modules.AICallback = components.AICallback
	modules.Notifications = nil
	modules.Content = nil
	modules.AdminConfig = nil
	return modules, nil
}
