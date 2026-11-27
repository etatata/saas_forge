package identity

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/identity/store"
	"errors"
	"strings"
	"testing"
)

func TestPermissionConfigurationIsDetachedAndRejectsWildcard(t *testing.T) {
	cfg := Config{Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test", AllowedPermissions: []string{"catalog.read"}}
	cfg.Store = store.New(new(sql.DB))
	cfg.Transact = func(context.Context, func(Store) error) error {
		t.Fatal("unconfigured permission opened transaction")
		return nil
	}
	service, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AllowedPermissions[0] = "admin.manage"
	err = service.AdminWrite(context.Background(), Session{IdentityDomain: Admin}, "admin.manage", nil, func(Store, AccountRecord) error { t.Fatal("unconfigured permission reached callback"); return nil })
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("configuration alias broadened authority: %v", err)
	}
	cfg.AllowedPermissions = []string{"*"}
	if _, err = New(cfg); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wildcard configuration accepted: %v", err)
	}
	cfg.AllowedPermissions = []string{"catalog.read", "catalog.read"}
	if _, err = New(cfg); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate configuration accepted: %v", err)
	}
}
