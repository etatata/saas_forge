//go:build integration

package store

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/content"
	"saasforge.local/backend/internal/database"
	migrations "saasforge.local/backend/migrations-saasforge"
)

func TestLocalizedPublishIsAtomicWhenOneLocaleIsNotApproved(t *testing.T) {
	dsn := testDatabaseDSN(t)
	ctx := context.Background()
	testDSN, cleanup := isolatedDatabase(t, dsn)
	defer cleanup()
	sqlDB, err := sql.Open("pgx", testDSN)
	require.NoError(t, err)
	defer sqlDB.Close()
	require.NoError(t, database.Migrate(ctx, sqlDB, migrations.Files))
	poll, err := pgxpool.New(ctx, testDSN)
	require.NoError(t, err)
	defer poll.Close()

	repo := New(poll)
	for _, locale := range []string{"zh-CN", "en-US"} {
		require.NoError(t, repo.SaveDraft(ctx, content.Entry{Kind: "blog_post", Locale: locale, Slug: "guide", Title: locale}, nil, nil))
		require.NoError(t, repo.Review(ctx, "blog_post", locale, "guide", "review"))
	}
	require.NoError(t, repo.Review(ctx, "blog_post", "zh-CN", "guide", "approve"))

	require.Error(t, repo.PublishKind(ctx, "blog_post", "guide", []string{"zh-CN", "en-US"}))
	var published int
	require.NoError(t, poll.QueryRow(ctx, `SELECT count(*) FROM content_entries WHERE kind='blog_post' AND slug='guide' AND status='published'`).Scan(&published))
	require.Zero(t, published, "localized publication must be atomic")
}

func testDatabaseDSN(t *testing.T) string {
	t.Helper()
	// The integration suite's isolatedDatabase helper owns creation and cleanup.
	// Keep the DSN explicit so this test cannot touch a development database.
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	return dsn
}
