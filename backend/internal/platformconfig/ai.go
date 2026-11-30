package platformconfig

type AIProviderSummary struct {
	Namespace   string `json:"namespace"`
	Provider    string `json:"provider"`
	Source      string `json:"source"`
	Revision    int64  `json:"revision"`
	ProbeStatus string `json:"probeStatus"`
}
