package content

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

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

func NormalizeSEO(contentTitle string, input map[string]any) (map[string]any, error) {
	result := make(map[string]any, len(input)+4)
	for key, value := range input {
		result[key] = value
	}
	textField := func(key, fallback string) (string, error) {
		value, ok := input[key]
		if !ok || value == nil {
			return fallback, nil
		}
		text, ok := value.(string)
		if !ok {
			return "", fmt.Errorf("seo.%s must be a string", key)
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return fallback, nil
		}
		return text, nil
	}

	title, err := textField("title", strings.TrimSpace(contentTitle))
	if err != nil {
		return nil, err
	}
	description, err := textField("description", title)
	if err != nil {
		return nil, err
	}
	ogTitle, err := textField("ogTitle", title)
	if err != nil {
		return nil, err
	}
	ogDescription, err := textField("ogDescription", description)
	if err != nil {
		return nil, err
	}
	result["title"] = title
	result["description"] = description
	result["ogTitle"] = ogTitle
	result["ogDescription"] = ogDescription
	if image, ok := input["ogImage"]; ok && image != nil {
		value, ok := image.(string)
		if !ok || !strings.HasPrefix(value, "/media/") || strings.ContainsAny(value, "\r\n") {
			return nil, errors.New("seo.ogImage must reference a controlled media path")
		}
		result["ogImage"] = value
	}
	return result, nil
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
