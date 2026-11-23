package content

import "testing"

func TestMetadataIncludesCanonicalAlternatesAndJSONLD(t *testing.T) {
	metadata := Metadata(Entry{Slug: "home", Locale: "zh-CN", Title: "首页"}, "https://saasforge.example", []string{"zh-CN", "en-US"})
	if metadata.Canonical != "https://saasforge.example/zh-CN/pages/home" {
		t.Fatal(metadata.Canonical)
	}
	if metadata.Alternate["en-US"] == "" || metadata.JSONLD["@type"] != "WebPage" {
		t.Fatalf("incomplete metadata: %#v", metadata)
	}
}
