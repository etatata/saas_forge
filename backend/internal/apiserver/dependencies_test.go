package apiserver

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"testing"

	"dianying.local/backend/internal/identity"
)

type assemblyTransactions struct{}

func (assemblyTransactions) WithinTx(context.Context, func(*sql.Tx) error) error {
	return errors.New("unexpected transaction during dependency assembly")
}
func (assemblyTransactions) WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error {
	return errors.New("unexpected workspace transaction during dependency assembly")
}
func (assemblyTransactions) RevalidateWorkspaceTx(context.Context, *sql.Tx, identity.Session, string) error {
	return errors.New("unexpected authorization during dependency assembly")
}
func (assemblyTransactions) WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error {
	return errors.New("unexpected admin transaction during dependency assembly")
}
func (assemblyTransactions) WithAdminSnapshotTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error {
	return errors.New("unexpected admin snapshot transaction during dependency assembly")
}
func (assemblyTransactions) RevalidateAdminTx(context.Context, *sql.Tx, identity.Session, string) error {
	return errors.New("unexpected admin authorization during dependency assembly")
}
func (assemblyTransactions) WithFreshAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error {
	return errors.New("unexpected fresh admin transaction during dependency assembly")
}

func TestDependencyBuildersRejectPartialAuthorization(t *testing.T) {
	for name, build := range map[string]func(BuildOptions) (Options, error){"merchant": BuildMerchantDependencies, "admin": BuildAdminDependencies} {
		for _, in := range []BuildOptions{{Identity: &identity.Service{}}, {Transactions: assemblyTransactions{}}} {
			if _, err := build(in); err == nil {
				t.Errorf("%s accepted incomplete authorization assembly", name)
			}
		}
	}
}

func TestMerchantBuilderPropagatesPrivateInputConfigurationFailure(t *testing.T) {
	_, err := BuildMerchantDependencies(BuildOptions{Identity: &identity.Service{}, Transactions: assemblyTransactions{}, DraftKey: []byte("short")})
	if err == nil {
		t.Fatal("invalid private-input key was silently ignored")
	}
}

func TestEnvironmentAssemblyRejectsEveryNonemptyInvalidDraftKey(t *testing.T) {
	for _, key := range []string{"ASSET_DEV_MODE", "DEV_ASSET_DIR", "DEV_MEDIA_IMAGE"} {
		t.Setenv(key, "")
	}
	for _, encoded := range []string{"not-base64", "c2hvcnQ=", "\r\n"} {
		t.Run(encoded, func(t *testing.T) {
			t.Setenv("CREATION_DRAFT_KEY", encoded)
			if _, err := buildDependenciesFromEnv(identity.Merchant, BuildOptions{Identity: &identity.Service{}, Transactions: assemblyTransactions{}}); err == nil {
				t.Fatal("nonempty invalid draft key enabled API assembly")
			}
		})
	}
}

func TestEnvironmentAssemblyRetainsUnconfiguredLivenessAndRejectsInvalidAssets(t *testing.T) {
	for _, key := range []string{"ASSET_DEV_MODE", "DEV_ASSET_DIR", "DEV_MEDIA_IMAGE", "CREATION_DRAFT_KEY"} {
		t.Setenv(key, "")
	}
	for _, domain := range []identity.Domain{identity.Merchant, identity.Admin} {
		out, err := buildDependenciesFromEnv(domain, BuildOptions{})
		if err != nil {
			t.Fatal(err)
		}
		router := NewMerchantRouter(out)
		if domain == identity.Admin {
			router = NewAdminRouter(out)
		}
		for path, want := range map[string]int{"/api/v1/health/live": 200, "/api/v1/health/ready": 503} {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
			if response.Code != want {
				t.Fatalf("%s %s: got %d want %d", domain, path, response.Code, want)
			}
		}
	}
	t.Setenv("ASSET_DEV_MODE", "true")
	for _, domain := range []identity.Domain{identity.Merchant, identity.Admin} {
		if _, err := buildDependenciesFromEnv(domain, BuildOptions{}); err == nil {
			t.Fatalf("%s ignored incomplete asset configuration without database", domain)
		}
	}
}
