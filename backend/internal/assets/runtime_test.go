package assets

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"dianying.local/backend/internal/accesspolicy"
	systemlibrarystore "dianying.local/backend/internal/assets/store/systemlibrary"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
)

func TestDevelopmentAssetConfigRequiresExplicitLocalMode(t *testing.T) {
	t.Setenv("ASSET_DEV_MODE", "")
	t.Setenv("DEV_ASSET_DIR", "")
	t.Setenv("DEV_MEDIA_IMAGE", "")
	s, e := OpenFromEnv(Config{})
	if e != nil || s != nil {
		t.Fatal("unset development mode was not disabled", e)
	}
	auth, e := identity.New(identityinfra.Configure(new(sql.DB), identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test"}))
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("DEV_ASSET_DIR", filepath.Join(t.TempDir(), "assets"))
	t.Setenv("DEV_MEDIA_IMAGE", "sha256:"+strings.Repeat("a", 64))
	if _, e = OpenFromEnv(assetConfig(auth, identityinfra.Transactions{Identity: auth}, nil)); e == nil {
		t.Fatal("directory enabled uploads implicitly")
	}
	t.Setenv("ASSET_DEV_MODE", "true")
	if _, e = OpenFromEnv(assetConfig(auth, identityinfra.Transactions{Identity: auth}, nil)); e == nil {
		t.Fatal("public origin enabled local uploads")
	}
	local, e := identity.New(identityinfra.Configure(new(sql.DB), identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301"}))
	if e != nil {
		t.Fatal(e)
	}
	if s, e = OpenFromEnv(assetConfig(local, identityinfra.Transactions{Identity: local}, nil)); e != nil || s == nil {
		t.Fatal("explicit local uploads unavailable", e)
	}
	t.Setenv("DEV_MEDIA_IMAGE", "mutable-tag:latest")
	if _, e = OpenFromEnv(assetConfig(local, identityinfra.Transactions{Identity: local}, nil)); e == nil {
		t.Fatal("mutable image accepted")
	}
}

func TestSystemAssetImportUsesTheSameExplicitLocalMediaSettings(t *testing.T) {
	db := new(sql.DB)
	t.Setenv("ASSET_DEV_MODE", "")
	t.Setenv("DEV_ASSET_DIR", filepath.Join(t.TempDir(), "assets"))
	t.Setenv("DEV_MEDIA_IMAGE", "sha256:"+strings.Repeat("a", 64))
	auth, e := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301"}))
	if e != nil {
		t.Fatal(e)
	}
	if _, e := OpenSystemLibraryFromEnv(systemlibrarystore.Transactions(identityinfra.Transactions{DB: db, Identity: auth}), nil, "test:operator"); e == nil {
		t.Fatal("system asset import enabled without explicit local mode")
	}
	t.Setenv("ASSET_DEV_MODE", "true")
	lib, e := OpenSystemLibraryFromEnv(systemlibrarystore.Transactions(identityinfra.Transactions{DB: db, Identity: auth}), nil, "test:operator")
	if e != nil || lib == nil {
		t.Fatal("explicit local media settings rejected", e)
	}
	if _, ok := lib.validator.(DockerValidator); !ok {
		t.Fatal("system asset import does not use the isolated media decoder")
	}
	t.Setenv("DEV_MEDIA_IMAGE", "mutable-tag:latest")
	if _, e := OpenSystemLibraryFromEnv(systemlibrarystore.Transactions(identityinfra.Transactions{DB: db, Identity: auth}), nil, "test:operator"); e == nil {
		t.Fatal("mutable decoder image accepted")
	}
}
