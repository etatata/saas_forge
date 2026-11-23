package catalog

import "testing"

func TestDefaultCatalogIncludesAllRequestedMediaAndProviders(t *testing.T) {
	catalog := DefaultCatalog()
	providers := map[string]bool{}
	for _, provider := range catalog.Providers {
		providers[provider.Key] = provider.Enabled
	}
	for _, key := range []string{"openrouter", "replicate", "fal.ai"} {
		if !providers[key] {
			t.Fatalf("provider %q is missing or disabled", key)
		}
	}
	media := map[MediaType]bool{}
	for _, capability := range catalog.Capabilities {
		media[capability.MediaType] = capability.Active
	}
	for _, kind := range []MediaType{Text, Image, Audio, Video} {
		if !media[kind] {
			t.Fatalf("media type %q is missing or inactive", kind)
		}
	}
}
