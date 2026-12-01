package content

import "time"

type Entry struct {
	Kind         string
	Slug         string
	Locale       string
	Title        string
	Body         map[string]any
	SEO          map[string]any
	Status       string
	Canonical    string
	Version      int
	ReviewStatus string
	UpdatedAt    time.Time
	PublishedAt  time.Time
}

type SEO struct {
	Title       string
	Description string
	Canonical   string
	Alternate   map[string]string
	JSONLD      map[string]any
}

func Metadata(entry Entry, siteURL string, locales []string) SEO {
	canonical := siteURL + "/" + entry.Locale + "/pages/" + entry.Slug
	alternate := make(map[string]string, len(locales))
	for _, locale := range locales {
		alternate[locale] = siteURL + "/" + locale + "/pages/" + entry.Slug
	}
	return SEO{Title: entry.Title, Canonical: canonical, Alternate: alternate, JSONLD: map[string]any{"@context": "https://schema.org", "@type": "WebPage", "name": entry.Title, "url": canonical}}
}

func Public(entries []Entry) []Entry {
	result := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.Status == "published" {
			result = append(result, entry)
		}
	}
	return result
}
