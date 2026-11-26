package store

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestProviderConfigStoreActivatesCanonicalProvider(t *testing.T) {
	queryer := &fakeQuerier{affected: 1}
	if err := NewProviderConfigStore(queryer).ActivateProvider(context.Background(), "openrouter"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(queryer.query, "UPDATE ai_providers") {
		t.Fatalf("activate query = %q", queryer.query)
	}
}

func TestProviderConfigStorePublishesCanonicalPrice(t *testing.T) {
	queryer := &fakeQuerier{}
	if err := NewProviderConfigStore(queryer).PublishPrice(context.Background(), "capability", "provider", 3); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(queryer.query, "INSERT INTO ai_prices") || !strings.Contains(queryer.query, "effective_to") {
		t.Fatalf("publish query = %q", queryer.query)
	}
}

type fakeQuerier struct {
	query    string
	affected int64
}

func (f *fakeQuerier) Exec(_ context.Context, query string, _ ...any) (pgconn.CommandTag, error) {
	f.query = query
	return pgconn.NewCommandTag("UPDATE " + string(rune('0'+f.affected))), nil
}
