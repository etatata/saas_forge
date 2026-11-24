package content

import "errors"

type Service struct{ entries map[string]Entry }

func NewService() *Service { return &Service{entries: map[string]Entry{}} }

func (s *Service) SaveDraft(entry Entry) error {
	if entry.Slug == "" || entry.Locale == "" || entry.Title == "" {
		return errors.New("content fields are required")
	}
	entry.Status = "draft"
	entry.ReviewStatus = "draft"
	entry.Version++
	s.entries[entry.Locale+":"+entry.Slug] = entry
	return nil
}

func (s *Service) SubmitReview(locale, slug string) error {
	key := locale + ":" + slug
	entry, ok := s.entries[key]
	if !ok {
		return errors.New("content entry not found")
	}
	entry.ReviewStatus = "review"
	s.entries[key] = entry
	return nil
}

func (s *Service) Approve(locale, slug string) error {
	key := locale + ":" + slug
	entry, ok := s.entries[key]
	if !ok {
		return errors.New("content entry not found")
	}
	entry.ReviewStatus = "approved"
	s.entries[key] = entry
	return nil
}

func (s *Service) Publish(locale, slug string) (Entry, error) {
	key := locale + ":" + slug
	entry, ok := s.entries[key]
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

func (s *Service) ReadyForPublish(slug string, locales []string) bool {
	for _, locale := range locales {
		entry, ok := s.entries[locale+":"+slug]
		if !ok || entry.ReviewStatus != "approved" {
			return false
		}
	}
	return true
}
