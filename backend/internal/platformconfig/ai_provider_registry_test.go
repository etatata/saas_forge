package platformconfig

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAIProviderRegistryRedactsEachNamespace(t *testing.T) {
	registry := NewRegistry()
	for _, namespace := range []string{"ai-openrouter", "ai-replicate", "ai-falai"} {
		t.Run(namespace, func(t *testing.T) {
			payload := map[string]any{"api_key": "test-only-provider-value"}
			require.NoError(t, registry.Validate(namespace, payload))
			preview, err := registry.Redact(namespace, payload)
			require.NoError(t, err)
			require.Equal(t, RedactedSecret, preview["api_key"])
			payload["credits_per_call"] = 1
			require.ErrorIs(t, registry.Validate(namespace, payload), ErrUnknownField)
		})
	}
}
