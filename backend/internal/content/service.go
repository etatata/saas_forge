package content

import (
	"errors"
	"time"
)

var ErrConflict = errors.New("content entry has changed")
var ErrNotFound = errors.New("content entry not found")

type Service struct{ entries map[string]Entry }

func NewService() *Service { return &Service{entries: map[string]Entry{}} }

func (s *Service) SaveDraft(entry Entry) error {
	if entry.Slug == "" || entry.Locale == "" || entry.Title == "" {
		return errors.New("content fields are required")
	}
	if entry.Kind == "" {
		entry.Kind = "landing_page"
	}
	entry.Status = "draft"
	entry.ReviewStatus = "draft"
	entry.Version++
	s.entries[entry.Kind+":"+entry.Locale+":"+entry.Slug] = entry
	return nil
}

func (s *Service) PublishDirect(entry Entry) error {
	if entry.Kind != "blog_post" && entry.Kind != "documentation" {
		return errors.New("direct publishing is limited to blog posts and documentation")
	}
	if entry.Locale != "zh-CN" && entry.Locale != "en-US" {
		return errors.New("content locale is unsupported")
	}
	if entry.Slug == "" || entry.Title == "" {
		return errors.New("content fields are required")
	}
	key := entry.Kind + ":" + entry.Locale + ":" + entry.Slug
	if current, ok := s.entries[key]; ok {
		entry.Version = current.Version + 1
	}
	entry.Status = "published"
	entry.ReviewStatus = "approved"
	entry.PublishedAt = time.Now()
	s.entries[key] = entry
	return nil
}

func (s *Service) Archive(kind, locale, slug string) error {
	if kind != "blog_post" && kind != "documentation" {
		return errors.New("only blog posts and documentation can be archived")
	}
	key := kind + ":" + locale + ":" + slug
	entry, ok := s.entries[key]
	if !ok {
		return ErrNotFound
	}
	entry.Status = "archived"
	entry.ReviewStatus = "approved"
	s.entries[key] = entry
	return nil
}

func (s *Service) SubmitReview(locale, slug string) error {
	key, entry, ok := s.find(locale, slug)
	if !ok {
		return errors.New("content entry not found")
	}
	entry.ReviewStatus = "review"
	s.entries[key] = entry
	return nil
}

func (s *Service) Approve(locale, slug string) error {
	key, entry, ok := s.find(locale, slug)
	if !ok {
		return errors.New("content entry not found")
	}
	entry.ReviewStatus = "approved"
	s.entries[key] = entry
	return nil
}

func (s *Service) Publish(locale, slug string) (Entry, error) {
	key, entry, ok := s.find(locale, slug)
	if !ok {
		return Entry{}, errors.New("content entry not found")
	}
	if entry.ReviewStatus != "approved" {
		return Entry{}, errors.New("content entry is not approved")
	}
	entry.Status = "published"
	s.entries[key] = entry
	return entry, nil
}

func (s *Service) Published(locale string) []Entry {
	result := make([]Entry, 0)
	for _, entry := range s.entries {
		if entry.Locale == locale && entry.Status == "published" {
			result = append(result, entry)
		}
	}
	return result
}

func (s *Service) find(locale, slug string) (string, Entry, bool) {
	key := "landing_page:" + locale + ":" + slug
	if entry, ok := s.entries[key]; ok {
		return key, entry, true
	}
	for key, entry := range s.entries {
		if entry.Locale == locale && entry.Slug == slug {
			return key, entry, true
		}
	}
	return key, Entry{}, false
}
func (s *Service) Entry(locale, kind, slug string) Entry { return s.entries[kind+":"+locale+":"+slug] }
func (s *Service) Entries(locale, kind string) []Entry {
	result := make([]Entry, 0)
	for _, entry := range s.entries {
		if entry.Locale == locale && entry.Kind == kind {
			result = append(result, entry)
		}
	}
	return result
}
func (s *Service) ReadyForPublish(slug string, locales []string) bool {
	for _, locale := range locales {
		entry, ok := s.entries["landing_page:"+locale+":"+slug]
		if !ok || entry.ReviewStatus != "approved" {
			return false
		}
	}
	return true
}

func (s *Service) ReadyForPublishKind(kind, slug string, locales []string) bool {
	for _, locale := range locales {
		entry, ok := s.entries[kind+":"+locale+":"+slug]
		if !ok || entry.ReviewStatus != "approved" {
			return false
		}
	}
	return true
}

func (s *Service) PublishKind(kind, slug string, locales []string) ([]Entry, error) {
	if !s.ReadyForPublishKind(kind, slug, locales) {
		return nil, errors.New("content locales are not approved")
	}
	result := make([]Entry, 0, len(locales))
	for _, locale := range locales {
		key := kind + ":" + locale + ":" + slug
		entry := s.entries[key]
		entry.Status = "published"
		s.entries[key] = entry
		result = append(result, entry)
	}
	return result, nil
}
