// Package bootstrap is the process composition root for durable adapters.
// It owns construction and validation, while domain usecases depend on ports.
package bootstrap

import (
	"errors"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	adminstore "saasforge.local/backend/internal/admin/store"
	contentstore "saasforge.local/backend/internal/content/store"
	"saasforge.local/backend/internal/credits/store"
	identityinfra "saasforge.local/backend/internal/identity/infra"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	notificationstore "saasforge.local/backend/internal/notification/store"
)

type Components struct {
	Identity      identityusecase.AuthPort
	OAuth         identityusecase.OAuthExchangePort
	Credits       *store.Store
	Notifications *notificationstore.Store
	Content       *contentstore.Store
	Admin         *adminstore.Store
}

func Build(pool *pgxpool.Pool) (Components, error) {
	if pool == nil {
		return Components{}, errors.New("bootstrap database pool is required")
	}
	identity, err := identityinfra.NewPgxAuthService(pool)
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
	return Components{
		Identity:      identity,
		OAuth:         oauth,
		Credits:       store.New(pool),
		Notifications: notificationstore.New(pool),
		Content:       contentstore.New(pool),
		Admin:         adminstore.New(pool),
	}, nil
}
