package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/content"
)

type PublicQuerier interface {
	Querier
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type PublicStore struct{ q PublicQuerier }

func NewPublic(q PublicQuerier) *PublicStore { return &PublicStore{q: q} }

func (s *PublicStore) ListPublishedContent(ctx context.Context, kind, locale string) ([]map[string]any, error) {
	if s == nil || s.q == nil {
		return nil, errors.New("content repository is required")
	}
	rows, err := s.q.Query(ctx, `SELECT kind, locale, slug, title, body, seo, updated_at, published_at FROM content_entries WHERE kind=$1 AND locale=$2 AND status='published' ORDER BY published_at DESC NULLS LAST, directory_order ASC NULLS LAST, slug ASC`, kind, locale)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]map[string]any, 0)
	for rows.Next() {
		entry, err := scanPublicEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s *PublicStore) GetPublishedContent(ctx context.Context, kind, locale, slug string) (map[string]any, error) {
	if s == nil || s.q == nil {
		return nil, errors.New("content repository is required")
	}
	entry, err := scanPublicEntry(s.q.QueryRow(ctx, `SELECT kind, locale, slug, title, body, seo, updated_at, published_at FROM content_entries WHERE kind=$1 AND locale=$2 AND slug=$3 AND status='published'`, kind, locale, slug))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, content.ErrNotFound
	}
	return entry, err
}

type publicRow interface{ Scan(...any) error }

func scanPublicEntry(row publicRow) (map[string]any, error) {
	var kind, locale, slug, title string
	var rawBody, rawSEO []byte
	var updatedAt time.Time
	var publishedAt *time.Time
	if err := row.Scan(&kind, &locale, &slug, &title, &rawBody, &rawSEO, &updatedAt, &publishedAt); err != nil {
		return nil, err
	}
	body, seo := map[string]any{}, map[string]any{}
	if len(rawBody) > 0 {
		if err := json.Unmarshal(rawBody, &body); err != nil {
			return nil, err
		}
	}
	if len(rawSEO) > 0 {
		if err := json.Unmarshal(rawSEO, &seo); err != nil {
			return nil, err
		}
	}
	entry := map[string]any{
		"kind": kind, "locale": locale, "slug": slug, "title": title,
		"body": body, "seo": seo, "updatedAt": updatedAt.UTC().Format(time.RFC3339Nano),
	}
	if publishedAt != nil {
		entry["publishedAt"] = publishedAt.UTC().Format(time.RFC3339Nano)
	}
	return entry, nil
}
