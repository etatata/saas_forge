package platformconfig

type AIProviderSummary struct {
	Namespace   string `json:"namespace"`
	Provider    string `json:"provider"`
	Source      string `json:"source"`
	Revision    int64  `json:"revision"`
	ProbeStatus string `json:"probeStatus"`
}

func AINamespace(provider string) string {
	for namespace, value := range map[string]string{"ai-openrouter": "openrouter", "ai-replicate": "replicate", "ai-falai": "fal.ai"} {
		if value == provider {
			return namespace
		}
	}
	return ""
}

// AINamespace maps the runtime provider key to its protected configuration namespace.
