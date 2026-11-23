package i18n

import "testing"

func TestResolveLocale(t *testing.T) {
	if Resolve("en-US") != "en-US" {
		t.Fatal("supported locale should be preserved")
	}
	if Resolve("fr-FR") != Default {
		t.Fatal("unknown locale should use default")
	}
}
