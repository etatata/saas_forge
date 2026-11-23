package content

import "testing"

func TestPublicFiltersDrafts(t *testing.T) {
	entries := Public([]Entry{{Slug: "draft", Status: "draft"}, {Slug: "home", Status: "published"}})
	if len(entries) != 1 || entries[0].Slug != "home" {
		t.Fatalf("unexpected public entries: %#v", entries)
	}
}
