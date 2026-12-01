//go:build integration

package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	adminstore "saasforge.local/backend/internal/admin/store"
	"saasforge.local/backend/internal/content"
	"saasforge.local/backend/internal/database"
	migrations "saasforge.local/backend/migrations-saasforge"
)

func TestContentAndAdminPersistenceSurvivesDatabaseReconnect(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	testDSN, cleanup := isolatedDatabase(t, dsn)
	defer cleanup()
	sqlDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := database.Migrate(ctx, sqlDB, migrations.Files); err != nil {
		t.Fatal(err)
	}

	pool, err := pgxpool.New(ctx, testDSN)
	if err != nil {
		t.Fatal(err)
	}
	var actorID, workspaceID string
	if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('content-admin-' || gen_random_uuid()::text || '@example.test') RETURNING id::text`).Scan(&actorID); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug) VALUES ('content admin', 'content-admin-' || gen_random_uuid()::text) RETURNING id::text`).Scan(&workspaceID); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	contentStore := New(pool)
	entry := content.Entry{Slug: "integration-entry", Locale: "zh-CN", Title: "Integration"}
	if err := contentStore.SaveDraft(ctx, entry, map[string]any{"body": "draft"}, map[string]any{"title": "Integration"}); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	if err := contentStore.SubmitReview(ctx, entry.Locale, entry.Slug); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	if err := contentStore.Approve(ctx, entry.Locale, entry.Slug); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	if err := contentStore.Publish(ctx, entry.Locale, entry.Slug); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	if err := adminstore.New(pool).AppendAudit(ctx, adminstore.AuditRecord{ActorUserID: actorID, WorkspaceID: workspaceID, Action: "content.publish", ResourceType: "content_entry", ResourceID: entry.Slug}); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	if err := adminstore.New(pool).RecordOperation(ctx, adminstore.OperationRecord{ActorUserID: actorID, Action: "content.publish", ResourceType: "content_entry", ResourceID: entry.Slug, IdempotencyKey: "content-publish-1"}); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	pool.Close()

	pool, err = pgxpool.New(ctx, testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM content_entries WHERE slug = $1`, entry.Slug).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "published" {
		t.Fatalf("content status = %q", status)
	}
	var audits, operations int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'content.publish'`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM admin_operations WHERE idempotency_key = 'content-publish-1'`).Scan(&operations); err != nil {
		t.Fatal(err)
	}
	if audits != 1 || operations != 1 {
		t.Fatalf("audits=%d operations=%d", audits, operations)
	}
}

func TestContentAndAdminWritesRollbackAtomically(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	testDSN, cleanup := isolatedDatabase(t, dsn)
	defer cleanup()
	sqlDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := database.Migrate(ctx, sqlDB, migrations.Files); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var actorID, workspaceID string
	if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('atomic-' || gen_random_uuid()::text || '@example.test') RETURNING id::text`).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug) VALUES ('atomic', 'atomic-' || gen_random_uuid()::text) RETURNING id::text`).Scan(&workspaceID); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	entry := content.Entry{Slug: "atomic-entry", Locale: "zh-CN", Title: "Atomic"}
	if err := New(tx).SaveDraft(ctx, entry, map[string]any{"body": "atomic"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := adminstore.New(tx).AppendAudit(ctx, adminstore.AuditRecord{ActorUserID: actorID, WorkspaceID: workspaceID, Action: "atomic.test", ResourceType: "content_entry", ResourceID: entry.Slug}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var contentRows, auditRows int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM content_entries WHERE slug = $1`, entry.Slug).Scan(&contentRows); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action = 'atomic.test'`).Scan(&auditRows); err != nil {
		t.Fatal(err)
	}
	if contentRows != 0 || auditRows != 0 {
		t.Fatalf("content=%d audit=%d", contentRows, auditRows)
	}
}

func TestDirectPublishPersistsOneCurrentEntryPerLocaleAndArchivesSelectedLocale(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	testDSN, cleanup := isolatedDatabase(t, dsn)
	defer cleanup()
	sqlDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := database.Migrate(ctx, sqlDB, migrations.Files); err != nil {
		t.Fatal(err)
	}

	poll, err := pgxpool.New(ctx, testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer poll.Close()
	repo := New(poll)
	if err := repo.PublishDirect(ctx, "blog_post", "zh-CN", "guide", "指南", map[string]any{"markdown": "中文"}, map[string]any{"title": "指南"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.PublishDirect(ctx, "blog_post", "en-US", "guide", "Guide", map[string]any{"markdown": "English"}, map[string]any{"title": "Guide"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.PublishDirect(ctx, "blog_post", "zh-CN", "guide", "更新后的指南", map[string]any{"markdown": "更新"}, map[string]any{"title": "更新后的指南"}); err != nil {
		t.Fatal(err)
	}

	var title, status string
	if err := poll.QueryRow(ctx, `SELECT title, status FROM content_entries WHERE kind='blog_post' AND locale='zh-CN' AND slug='guide'`).Scan(&title, &status); err != nil {
		t.Fatal(err)
	}
	if title != "更新后的指南" || status != "published" {
		t.Fatalf("zh entry title=%q status=%q", title, status)
	}
	if err := repo.Withdraw(ctx, "blog_post", "zh-CN", "guide"); err != nil {
		t.Fatal(err)
	}
	if err := poll.QueryRow(ctx, `SELECT status FROM content_entries WHERE kind='blog_post' AND locale='zh-CN' AND slug='guide'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "archived" {
		t.Fatalf("archived status=%q", status)
	}
	if err := poll.QueryRow(ctx, `SELECT status FROM content_entries WHERE kind='blog_post' AND locale='en-US' AND slug='guide'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "published" {
		t.Fatalf("en status=%q", status)
	}
}

func isolatedDatabase(t *testing.T, dsn string) (string, func()) {
	t.Helper()
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "content_integration_" + strings.TrimPrefix(fmt.Sprintf("%x", time.Now().UnixNano()), "-")
	adminURL := *parsed
	adminURL.Path = "/postgres"
	admin, err := sql.Open("pgx", adminURL.String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(`CREATE DATABASE "` + name + `"`); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	testURL := *parsed
	testURL.Path = "/" + name
	return testURL.String(), func() {
		_ = admin.Close()
		admin, err := sql.Open("pgx", adminURL.String())
		if err == nil {
			_, _ = admin.Exec(`DROP DATABASE IF EXISTS "` + name + `" WITH (FORCE)`)
			_ = admin.Close()
		}
	}
}
