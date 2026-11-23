package platformruntime

import "testing"

func TestNewModulesAssemblesSaaSForgeDomains(t *testing.T) {
	modules := NewModules()
	if modules.Identity == nil || modules.Subscription == nil || modules.Credits == nil || modules.Notifications == nil || modules.Content == nil || modules.AdminConfig == nil {
		t.Fatal("module assembly is incomplete")
	}
	if _, ok := modules.AIProviders.Resolve("openrouter"); !ok {
		t.Fatal("OpenRouter provider is missing")
	}
}
