package catalog

import "testing"

func TestCatalogSupportsProviderSwitchAndPriceVersion(t *testing.T) {
	catalog := DefaultCatalog()
	catalog.SetPrice(Price{CapabilityKey: "text-generation", ProviderKey: "openrouter", Credits: 4})
	catalog.SetPrice(Price{CapabilityKey: "text-generation", ProviderKey: "replicate", Credits: 6})
	provider, ok := catalog.ProviderFor("text-generation", "replicate")
	if !ok || provider.Key != "replicate" {
		t.Fatalf("unexpected provider: %#v", provider)
	}
	if catalog.Prices[1].Credits != 6 {
		t.Fatalf("unexpected price: %#v", catalog.Prices)
	}
}
