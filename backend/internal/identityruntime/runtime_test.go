package identityruntime

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/identity"
	"reflect"
	"strings"
	"testing"
)

func TestBootstrapReturnsExplicitCoreAndTransactions(t *testing.T) {
	typ := reflect.TypeOf(OpenFromEnvForRole).Out(0).Elem()
	if _, ok := typ.FieldByName("Identity"); !ok {
		t.Fatalf("bootstrap hides core service in %v", typ)
	}
	if _, ok := typ.FieldByName("Transactions"); !ok {
		t.Fatalf("bootstrap hides SQL transaction owner in %v", typ)
	}
}
func TestMissingDatabaseKeepsLivenessBootstrap(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	runtime, closeRuntime, err := OpenFromEnvForRole(context.Background(), "worker")
	if err != nil || runtime != nil || closeRuntime == nil {
		t.Fatalf("unconfigured bootstrap: runtime=%v cleanup=%v err=%v", runtime, closeRuntime != nil, err)
	}
	closeRuntime()
}

func TestRuntimeBindsCoreAndTransactionsToSameInstance(t *testing.T) {
	cfg := identity.Config{Key: []byte(strings.Repeat("T", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test"}
	firstDB, secondDB := new(sql.DB), new(sql.DB)
	first, err := configure(firstDB, cfg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := configure(secondDB, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, bound := range []struct {
		runtime *Runtime
		db      *sql.DB
	}{{first, firstDB}, {second, secondDB}} {
		if bound.runtime.Identity == nil || bound.runtime.Transactions.Identity != bound.runtime.Identity || bound.runtime.Transactions.DB != bound.db {
			t.Fatal("transaction owner lost its runtime core or pool binding")
		}
	}
	if first.Identity == second.Identity {
		t.Fatal("independent runtimes unexpectedly share an identity core")
	}
}
