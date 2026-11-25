// Package bootstrap is the process composition root for durable adapters.
// It owns construction and validation, while domain usecases depend on ports.
package bootstrap

import (
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
	"saasforge.local/backend/internal/credits/store"
	identityinfra "saasforge.local/backend/internal/identity/infra"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	notificationstore "saasforge.local/backend/internal/notification/store"
)

type Components struct {
	Identity      identityusecase.AuthPort
	Credits       *store.Store
	Notifications *notificationstore.Store
}

func Build(pool *pgxpool.Pool) (Components, error) {
	if pool == nil {
		return Components{}, errors.New("bootstrap database pool is required")
	}
	identity, err := identityinfra.NewPgxAuthService(pool)
	if err != nil {
		return Components{}, err
	}
	return Components{
		Identity:      identity,
		Credits:       store.New(pool),
		Notifications: notificationstore.New(pool),
	}, nil
}
