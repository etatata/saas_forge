// Package bootstrap is the process composition root for durable adapters.
// It owns construction and validation, while domain usecases depend on ports.
package bootstrap

import (
	"errors"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	adminstore "saasforge.local/backend/internal/admin/store"
	adminusecase "saasforge.local/backend/internal/admin/usecase"
	"saasforge.local/backend/internal/ai/provider"
	aistore "saasforge.local/backend/internal/ai/store"
	contentstore "saasforge.local/backend/internal/content/store"
	"saasforge.local/backend/internal/credits/store"
	identityinfra "saasforge.local/backend/internal/identity/infra"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	notificationstore "saasforge.local/backend/internal/notification/store"
	paymentstore "saasforge.local/backend/internal/payment/store"
	paymentusecase "saasforge.local/backend/internal/payment/usecase"
)

type Components struct {
	Identity        identityusecase.AuthPort
	OAuth           identityusecase.OAuthExchangePort
	Credits         *store.Store
	Notifications   *notificationstore.Store
	Content         *contentstore.Store
	Admin           *adminstore.Store
	Payment         *paymentstore.Store
	PaymentService  *paymentusecase.DurableService
	PaymentCallback PaymentCallbackHandler
	AICallback      AICallbackHandler
	ProviderManager adminusecase.ProviderManager
	PricePublisher  adminusecase.PricePublisher
}

func Build(pool *pgxpool.Pool) (Components, error) {
	if pool == nil {
		return Components{}, errors.New("bootstrap database pool is required")
	}
	allowedRedirects := map[string]struct{}{}
	for _, redirect := range strings.Split(os.Getenv("OAUTH_REDIRECT_ALLOWLIST"), ",") {
		if redirect = strings.TrimSpace(redirect); redirect != "" {
			allowedRedirects[redirect] = struct{}{}
		}
	}
	identity, err := identityinfra.NewPgxAuthServiceWithConfig(pool, identityinfra.OAuthConfig{AllowedRedirects: allowedRedirects})
	if err != nil {
		return Components{}, err
	}
	endpoints := map[string]string{}
	if endpoint := os.Getenv("GOOGLE_OAUTH_EXCHANGE_URL"); endpoint != "" {
		endpoints["google"] = endpoint
	}
	if endpoint := os.Getenv("GITHUB_OAUTH_EXCHANGE_URL"); endpoint != "" {
		endpoints["github"] = endpoint
	}
	var oauth identityusecase.OAuthExchangePort
	if len(endpoints) > 0 {
		oauth = identityinfra.NewOAuthHTTPExchanger(endpoints, nil)
	}
	payment := paymentstore.New(pool)
	paymentService, err := paymentusecase.NewDurableService(payment)
	if err != nil {
		return Components{}, err
	}
	providers := provider.NewRegistry(provider.OpenRouter(), provider.Replicate(), provider.FalAI(), provider.Bailian())
	return Components{
		Identity:        identity,
		OAuth:           oauth,
		Credits:         store.New(pool),
		Notifications:   notificationstore.New(pool),
		Content:         contentstore.New(pool),
		Admin:           adminstore.New(pool),
		Payment:         payment,
		PaymentService:  paymentService,
		PaymentCallback: newPaymentCallbackHandler(payment, os.Getenv("STRIPE_WEBHOOK_SECRET")),
		AICallback:      newAICallbackHandler(providers),
		ProviderManager: aistore.NewProviderConfigStore(pool),
		PricePublisher:  aistore.NewProviderConfigStore(pool),
	}, nil
}
