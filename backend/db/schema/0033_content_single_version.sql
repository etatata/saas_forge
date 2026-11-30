ALTER TABLE content_entries
  ADD COLUMN IF NOT EXISTS review_status text NOT NULL DEFAULT 'draft',
  ADD COLUMN IF NOT EXISTS directory_order integer NOT NULL DEFAULT 0;
ALTER TABLE content_entries DROP CONSTRAINT IF EXISTS content_entries_kind_check;
ALTER TABLE content_entries ADD CONSTRAINT content_entries_kind_check CHECK (kind IN ('landing_page','blog_post','documentation'));
ALTER TABLE content_entries DROP CONSTRAINT IF EXISTS content_entries_review_status_check;
ALTER TABLE content_entries ADD CONSTRAINT content_entries_review_status_check CHECK (review_status IN ('draft','review','approved'));
ALTER TABLE content_entries DROP CONSTRAINT IF EXISTS content_entries_slug_key;
CREATE UNIQUE INDEX IF NOT EXISTS content_entries_kind_locale_slug_key ON content_entries(kind, locale, slug);
CREATE INDEX IF NOT EXISTS idx_content_entries_public_kind_locale ON content_entries(kind, locale, status, directory_order, published_at DESC);
