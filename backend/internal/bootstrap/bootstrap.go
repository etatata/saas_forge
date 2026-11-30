// Package bootstrap is the process composition root for durable adapters.
// It owns construction and validation, while domain usecases depend on ports.
package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	adminstore "saasforge.local/backend/internal/admin/store"
	adminusecase "saasforge.local/backend/internal/admin/usecase"
	aicatalogstore "saasforge.local/backend/internal/ai/catalog/store"
	"saasforge.local/backend/internal/ai/provider"
	contentstore "saasforge.local/backend/internal/content/store"
	"saasforge.local/backend/internal/credits/store"
	"saasforge.local/backend/internal/filevault/port"
	filevaultstorage "saasforge.local/backend/internal/filevault/storage"
	"saasforge.local/backend/internal/identity"
	identityinfra "saasforge.local/backend/internal/identity/infra"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	"saasforge.local/backend/internal/notification"
	notificationstore "saasforge.local/backend/internal/notification/store"
	paymentstore "saasforge.local/backend/internal/payment/store"
	paymentusecase "saasforge.local/backend/internal/payment/usecase"
	subscriptionstore "saasforge.local/backend/internal/subscription/store"
	subscriptionusecase "saasforge.local/backend/internal/subscription/usecase"
	workspacestore "saasforge.local/backend/internal/workspace/repository"
)

type Components struct {
	Workspace            *workspacestore.CanonicalStore
	Identity             identityusecase.AuthPort
	Profile              identityusecase.ProfilePort
	OAuth                identityusecase.OAuthExchangePort
	OAuthAuthorization   map[string]identityusecase.OAuthAuthorizationPort
	Credits              *store.Store
	Notifications        *notificationstore.Store
	Content              *contentstore.Store
	Admin                *adminstore.Store
	Payment              *paymentstore.Store
	PaymentService       *paymentusecase.DurableService
	PaymentCallback      PaymentCallbackHandler
	AICallback           AICallbackHandler
	ProviderManager      adminusecase.ProviderManager
	PricePublisher       adminusecase.PricePublisher
	Mail                 func(context.Context, notification.Message) error
	Subscription         *subscriptionusecase.DurableService
	SubscriptionProvider subscriptionusecase.SubscriptionProvider
	PaymentProvider      paymentusecase.Provider
	ProjectFiles         func(port.ProjectConfig) (*filevaultstorage.ProjectBackend, error)
	R2                   port.Remote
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
	workspaceStore := workspacestore.NewCanonicalStore(pool, identityinfra.WorkspacePreferences{})
	identity, err := identityinfra.NewPgxAuthServiceWithConfig(pool, identityinfra.OAuthConfig{AllowedRedirects: allowedRedirects}, workspaceStore)
	if err != nil {
		return Components{}, err
	}
	mail, err := configuredMail()
	if err != nil {
		return Components{}, err
	}
	r2, err := configuredR2()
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
	authorization := map[string]identityusecase.OAuthAuthorizationPort{}
	for provider, scope := range map[string]string{"google": "openid email profile", "github": "read:user user:email"} {
		prefix := strings.ToUpper(provider) + "_OAUTH_"
		endpoint, clientID := os.Getenv(prefix+"AUTHORIZATION_URL"), os.Getenv(prefix+"CLIENT_ID")
		if endpoint != "" || clientID != "" {
			authorization[provider] = identityinfra.OAuthAuthorization{Endpoint: endpoint, ClientID: clientID, Scope: scope}
		}
	}
	if len(endpoints) > 0 {
		oauth = identityinfra.NewOAuthHTTPExchanger(endpoints, nil)
	}
	payment := paymentstore.New(pool)
	paymentService, err := paymentusecase.NewDurableService(payment)
	if err != nil {
		return Components{}, err
	}
	subscriptionService, err := subscriptionusecase.NewDurableService(subscriptionstore.New(pool))
	if err != nil {
		return Components{}, err
	}
	var subscriptionProvider subscriptionusecase.SubscriptionProvider
	if endpoint := strings.TrimSpace(os.Getenv("SUBSCRIPTION_STATUS_ENDPOINT")); endpoint != "" {
		subscriptionProvider = httpSubscriptionProvider{endpoint: endpoint, token: os.Getenv("SUBSCRIPTION_STATUS_API_KEY")}
	}
	var paymentProvider paymentusecase.Provider
	if endpoint := strings.TrimSpace(os.Getenv("PAYMENT_STATUS_ENDPOINT")); endpoint != "" {
		paymentProvider = httpPaymentProvider{endpoint: endpoint, token: os.Getenv("PAYMENT_STATUS_API_KEY")}
	}
	providers := provider.NewRegistry(configuredProvider("openrouter", provider.OpenRouterHTTP), configuredProvider("replicate", provider.ReplicateHTTP), configuredProvider("fal.ai", provider.FalAIHTTP))
	return Components{
		Identity:             identity,
		Workspace:            workspaceStore,
		Profile:              identity,
		OAuth:                oauth,
		OAuthAuthorization:   authorization,
		Credits:              store.New(pool),
		Notifications:        notificationstore.New(pool),
		Content:              contentstore.New(pool),
		Admin:                adminstore.New(pool),
		Payment:              payment,
		PaymentService:       paymentService,
		PaymentCallback:      newPaymentCallbackHandler(payment, os.Getenv("STRIPE_WEBHOOK_SECRET")),
		AICallback:           newAICallbackHandler(providers),
		ProviderManager:      aicatalogstore.NewProviderConfigStore(pool),
		PricePublisher:       aicatalogstore.NewProviderConfigStore(pool),
		Mail:                 mail,
		Subscription:         subscriptionService,
		SubscriptionProvider: subscriptionProvider,
		PaymentProvider:      paymentProvider,
		ProjectFiles: func(c port.ProjectConfig) (*filevaultstorage.ProjectBackend, error) {
			return filevaultstorage.NewProjectStore(c, nil)
		},
		R2: r2,
	}, nil
}

type httpPaymentProvider struct{ endpoint, token string }

var _ paymentusecase.Provider = httpPaymentProvider{}

func (p httpPaymentProvider) FetchOrder(ctx context.Context, id string) (string, string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.endpoint, "/")+"/"+id, nil)
	if err != nil {
		return "", "", err
	}
	if p.token != "" {
		request.Header.Set("Authorization", "Bearer "+p.token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", "", fmt.Errorf("payment provider returned status %d", response.StatusCode)
	}
	var payload struct {
		Status  string `json:"status"`
		OrderID string `json:"provider_order_id"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil || payload.Status == "" {
		return "", "", errors.New("payment provider returned invalid status")
	}
	return payload.Status, payload.OrderID, nil
}

type httpSubscriptionProvider struct {
	endpoint string
	token    string
}

var _ subscriptionusecase.SubscriptionProvider = httpSubscriptionProvider{}

func (p httpSubscriptionProvider) FetchSubscription(ctx context.Context, id string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.endpoint, "/")+"/"+id, nil)
	if err != nil {
		return "", err
	}
	if p.token != "" {
		request.Header.Set("Authorization", "Bearer "+p.token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("subscription provider returned status %d", response.StatusCode)
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil || payload.Status == "" {
		return "", errors.New("subscription provider returned invalid status")
	}
	return payload.Status, nil
}

func configuredR2() (port.Remote, error) {
	endpoint := strings.TrimSpace(os.Getenv("R2_ENDPOINT"))
	bucket := strings.TrimSpace(os.Getenv("R2_BUCKET"))
	accessKey := strings.TrimSpace(os.Getenv("R2_ACCESS_KEY_ID"))
	secretKey := strings.TrimSpace(os.Getenv("R2_SECRET_ACCESS_KEY"))
	if endpoint == "" && bucket == "" && accessKey == "" && secretKey == "" {
		return nil, nil
	}
	if endpoint == "" || bucket == "" || accessKey == "" || secretKey == "" {
		return nil, errors.New("R2_ENDPOINT, R2_BUCKET, R2_ACCESS_KEY_ID and R2_SECRET_ACCESS_KEY must be configured together")
	}
	backend := filevaultstorage.Backend{
		ID: "r2-runtime", Provider: "cloudflare_r2", Bucket: bucket,
		Endpoint: endpoint, Region: "auto",
	}
	backend.Credentials.IDEnv = "R2_ACCESS_KEY_ID"
	backend.Credentials.SecretEnv = "R2_SECRET_ACCESS_KEY"
	return filevaultstorage.NewRemote(backend, os.Getenv, "runtime/backups/", nil)
}

func configuredMail() (func(context.Context, notification.Message) error, error) {
	resendKey, resendFrom := strings.TrimSpace(os.Getenv("RESEND_API_KEY")), strings.TrimSpace(os.Getenv("RESEND_FROM_EMAIL"))
	if (resendKey == "") != (resendFrom == "") {
		return nil, errors.New("RESEND_API_KEY and RESEND_FROM_EMAIL must be configured together")
	}
	if resendKey != "" {
		sender := &identity.ResendSender{APIKey: resendKey, From: resendFrom, Endpoint: os.Getenv("RESEND_ENDPOINT")}
		return func(ctx context.Context, message notification.Message) error {
			return sender.Send(ctx, identity.Message{To: message.Recipient, Subject: message.Subject, Text: message.Body})
		}, nil
	}
	addr, from := strings.TrimSpace(os.Getenv("SMTP_ADDR")), strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if addr == "" && from == "" {
		return nil, nil
	}
	if addr == "" || from == "" {
		return nil, errors.New("SMTP_ADDR and SMTP_FROM must be configured together")
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return nil, errors.New("SMTP_ADDR must be host:port")
	}
	sender := &identity.SMTPSender{Addr: addr, From: from, Username: os.Getenv("SMTP_USERNAME"), Password: os.Getenv("SMTP_PASSWORD")}
	return func(ctx context.Context, message notification.Message) error {
		return sender.Send(ctx, identity.Message{To: message.Recipient, Subject: message.Subject, Text: message.Body})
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
		return provider.OpenRouter()
	}
}
