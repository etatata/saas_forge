package catalog

import "time"

type MediaType string

const (
	Text  MediaType = "text"
	Image MediaType = "image"
	Audio MediaType = "audio"
	Video MediaType = "video"
)

type Provider struct {
	Key     string
	Name    string
	Enabled bool
}

type Capability struct {
	Key       string
	MediaType MediaType
	Active    bool
}

type Price struct {
	CapabilityKey string
	ProviderKey   string
	Credits       int64
	CostMinor     int64
	EffectiveFrom time.Time
	EffectiveTo   *time.Time
}

type Catalog struct {
	Providers    []Provider
	Capabilities []Capability
	Prices       []Price
}

func (c Catalog) ProviderFor(capabilityKey, preferred string) (Provider, bool) {
	for _, price := range c.Prices {
		if price.CapabilityKey == capabilityKey && price.ProviderKey == preferred {
			for _, provider := range c.Providers {
				if provider.Key == preferred && provider.Enabled {
					return provider, true
				}
			}
		}
	}
	for _, capability := range c.Capabilities {
		if capability.Key != capabilityKey || !capability.Active {
			continue
		}
		for _, provider := range c.Providers {
			if provider.Enabled {
				return provider, true
			}
		}
	}
	return Provider{}, false
}

func (c *Catalog) SetPrice(price Price) {
	for index, current := range c.Prices {
		if current.CapabilityKey == price.CapabilityKey && current.ProviderKey == price.ProviderKey {
			c.Prices[index] = price
			return
		}
	}
	c.Prices = append(c.Prices, price)
}

func DefaultCatalog() Catalog {
	return Catalog{
		Providers: []Provider{
			{Key: "openrouter", Name: "OpenRouter", Enabled: true},
			{Key: "replicate", Name: "Replicate", Enabled: true},
			{Key: "fal.ai", Name: "fal.ai", Enabled: true},
		},
		Capabilities: []Capability{
			{Key: "text-generation", MediaType: Text, Active: true},
			{Key: "image-generation", MediaType: Image, Active: true},
			{Key: "audio-generation", MediaType: Audio, Active: true},
			{Key: "video-generation", MediaType: Video, Active: true},
		},
	}
}
