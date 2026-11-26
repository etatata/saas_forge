// Package bootstrap is the process composition root for durable adapters.
// It owns construction and validation, while domain usecases depend on ports.
package bootstrap

import (
	"errors"
	"net/http"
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
	providers := provider.NewRegistry(configuredProvider("openrouter", provider.OpenRouterHTTP), configuredProvider("replicate", provider.ReplicateHTTP), configuredProvider("fal.ai", provider.FalAIHTTP), configuredProvider("bailian", provider.BailianHTTP))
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

func configuredProvider(key string, httpFactory func(string, string, *http.Client) provider.Adapter) provider.Adapter {
	var endpointEnv, keyEnv string
	switch key {
	case "openrouter":
		endpointEnv, keyEnv = "OPENROUTER_ENDPOINT", "OPENROUTER_API_KEY"
	case "replicate":
		endpointEnv, keyEnv = "REPLICATE_ENDPOINT", "REPLICATE_API_KEY"
	case "fal.ai":
		endpointEnv, keyEnv = "FALAI_ENDPOINT", "FALAI_API_KEY"
	case "bailian":
		endpointEnv, keyEnv = "BAILIAN_ENDPOINT", "BAILIAN_API_KEY"
	}
	if endpoint := os.Getenv(endpointEnv); endpoint != "" {
		return httpFactory(endpoint, os.Getenv(keyEnv), http.DefaultClient)
	}
	switch key {
	case "openrouter":
		return provider.OpenRouter()
	case "replicate":
		return provider.Replicate()
	case "fal.ai":
		return provider.FalAI()
	default:
		return provider.Bailian()
	}
}
