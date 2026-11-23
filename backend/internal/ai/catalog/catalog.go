package catalog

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
}

type Catalog struct {
	Providers    []Provider
	Capabilities []Capability
	Prices       []Price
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
