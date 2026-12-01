// Package store persists content entries in the canonical content_entries table.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"saasforge.local/backend/internal/content"
)

type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Store struct{ q Querier }

var ErrConflict = errors.New("content entry has changed")

func New(q Querier) *Store { return &Store{q: q} }

func (s *Store) SaveDraft(ctx context.Context, entry content.Entry, body, seo map[string]any) error {
	if s == nil || s.q == nil {
		return errors.New("content repository is required")
	}
	if entry.Slug == "" || entry.Locale == "" || entry.Title == "" {
		return errors.New("content fields are required")
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return err
	}
	rawSEO, err := json.Marshal(seo)
	if err != nil {
		return err
	}
	_, err = s.q.Exec(ctx, `
		INSERT INTO content_entries (slug, kind, status, locale, title, body, seo, review_status)
		VALUES ($1, $2, 'draft', $3, $4, $5::jsonb, $6::jsonb, 'draft')
		ON CONFLICT (kind, locale, slug) DO UPDATE SET title = EXCLUDED.title,
			body = EXCLUDED.body, seo = EXCLUDED.seo, status = 'draft', review_status = 'draft', updated_at = now()`,
		entry.Slug, kind(entry), entry.Locale, entry.Title, rawBody, rawSEO)
	return err
}

func (s *Store) SaveContentDraft(ctx context.Context, kindName, locale, slug, title string, body, seo map[string]any, updatedAt string) error {
	entry := content.Entry{Kind: kindName, Locale: locale, Slug: slug, Title: title}
	if updatedAt == "" {
		return s.SaveDraft(ctx, entry, body, seo)
	}
	expected, err := time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return err
	}
	return s.SaveDraftIfVersion(ctx, entry, body, seo, expected)
}

func (s *Store) PublishDirect(ctx context.Context, kindName, locale, slug, title string, body, seo map[string]any) error {
	if s == nil || s.q == nil {
		return errors.New("content repository is required")
	}
	if kindName != "blog_post" && kindName != "documentation" {
		return errors.New("direct publishing is limited to blog posts and documentation")
	}
	if locale != "zh-CN" && locale != "en-US" {
		return errors.New("content locale is unsupported")
	}
	if slug == "" || title == "" {
		return errors.New("content fields are required")
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return err
	}
	rawSEO, err := json.Marshal(seo)
	if err != nil {
		return err
	}
	_, err = s.q.Exec(ctx, `
		INSERT INTO content_entries (slug, kind, status, locale, title, body, seo, review_status, published_at)
		VALUES ($1, $2, 'published', $3, $4, $5::jsonb, $6::jsonb, 'approved', now())
		ON CONFLICT (kind, locale, slug) DO UPDATE SET title = EXCLUDED.title,
			body = EXCLUDED.body, seo = EXCLUDED.seo, status = 'published',
			review_status = 'approved', published_at = now(), updated_at = now()`,
		slug, kindName, locale, title, rawBody, rawSEO)
	return err
}

func (s *Store) SaveDraftIfVersion(ctx context.Context, entry content.Entry, body, seo map[string]any, expected time.Time) error {
	if expected.IsZero() {
		return s.SaveDraft(ctx, entry, body, seo)
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return err
	}
	rawSEO, err := json.Marshal(seo)
	if err != nil {
		return err
	}
	tag, err := s.q.Exec(ctx, `UPDATE content_entries SET title=$4, body=$5::jsonb, seo=$6::jsonb, status='draft', review_status='draft', updated_at=now() WHERE kind=$1 AND locale=$2 AND slug=$3 AND updated_at=$7`, kind(entry), entry.Locale, entry.Slug, entry.Title, rawBody, rawSEO, expected)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Store) Review(ctx context.Context, kind, locale, slug, action string) error {
	if s == nil || s.q == nil {
		return errors.New("content repository is required")
	}
	target := "review"
	if action == "approve" {
		target = "approved"
	}
	tag, err := s.q.Exec(ctx, `UPDATE content_entries SET review_status=$4, updated_at=now() WHERE kind=$1 AND locale=$2 AND slug=$3`, kind, locale, slug, target)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return content.ErrNotFound
	}
	return nil
}
func (s *Store) PublishKind(ctx context.Context, kind, slug string, locales []string) error {
	if len(locales) != 2 {
		return errors.New("both locales are required")
	}
	var approved int
	if err := s.q.QueryRow(ctx, `SELECT count(*) FROM content_entries WHERE kind=$1 AND slug=$2 AND locale = ANY($3) AND review_status='approved'`, kind, slug, locales).Scan(&approved); err != nil {
		return err
	}
	if approved != len(locales) {
		return errors.New("content locales are not approved")
	}
	tag, err := s.q.Exec(ctx, `UPDATE content_entries SET status='published', published_at=now(), updated_at=now() WHERE kind=$1 AND slug=$2 AND locale = ANY($3) AND review_status='approved'`, kind, slug, locales)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 2 {
		return errors.New("content locales are not approved")
	}
	return nil
}

func (s *Store) Withdraw(ctx context.Context, kind, locale, slug string) error {
	if s == nil || s.q == nil {
		return errors.New("content repository is required")
	}
	status := "draft"
	if kind == "blog_post" || kind == "documentation" {
		status = "archived"
	}
	tag, err := s.q.Exec(ctx, `UPDATE content_entries SET status=$4, review_status='approved', published_at=NULL, updated_at=now() WHERE kind=$1 AND locale=$2 AND slug=$3`, kind, locale, slug, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("content entry not found")
	}
	return nil
}

func (s *Store) SubmitReview(ctx context.Context, locale, slug string) error {
	return s.transition(ctx, locale, slug, "review")
}

func (s *Store) Approve(ctx context.Context, locale, slug string) error {
	return s.transition(ctx, locale, slug, "approved")
}

func (s *Store) Publish(ctx context.Context, locale, slug string) error {
	_, err := s.q.Exec(ctx, `UPDATE content_entries SET status = 'published', published_at = now(), updated_at = now() WHERE locale = $1 AND slug = $2 AND status = 'approved'`, locale, slug)
	return err
}

func (s *Store) transition(ctx context.Context, locale, slug, status string) error {
	if s == nil || s.q == nil {
		return errors.New("content repository is required")
	}
	_, err := s.q.Exec(ctx, `UPDATE content_entries SET status = $3, updated_at = now() WHERE locale = $1 AND slug = $2`, locale, slug, status)
	return err
}

func kind(entry content.Entry) string {
	if entry.Kind != "" {
		return entry.Kind
	}
	if entry.Canonical != "" {
		return "blog_post"
	}
	return "landing_page"
}
