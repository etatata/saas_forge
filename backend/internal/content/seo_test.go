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

func TestNormalizeSEOUsesStableFallbacks(t *testing.T) {
	seo, err := NormalizeSEO("产品更新", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"title": "产品更新", "description": "产品更新", "ogTitle": "产品更新", "ogDescription": "产品更新",
	} {
		if seo[key] != want {
			t.Fatalf("seo[%q] = %#v, want %q", key, seo[key], want)
		}
	}
}

func TestNormalizeSEORejectsInvalidFieldsAndUnsafeImage(t *testing.T) {
	if _, err := NormalizeSEO("标题", map[string]any{"description": 12}); err == nil {
		t.Fatal("expected description type validation")
	}
	if _, err := NormalizeSEO("标题", map[string]any{"ogImage": "https://outside.example/image.png"}); err == nil {
		t.Fatal("expected unsafe image validation")
	}
}
