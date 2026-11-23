package usecase

import "testing"

func TestConfigServiceSwitchesOnlyEnabledProviders(t *testing.T) {
	service := NewConfigService()
	service.SetProvider(ProviderConfig{Key: "openrouter", Enabled: true})
	service.SetProvider(ProviderConfig{Key: "replicate", Enabled: false})
	if !service.ActivateProvider("openrouter") {
		t.Fatal("enabled provider should activate")
	}
	if service.ActivateProvider("replicate") {
		t.Fatal("disabled provider should not activate")
	}
	config, ok := service.ActiveProvider()
	if !ok || config.Key != "openrouter" {
		t.Fatalf("unexpected active provider: %#v", config)
	}
}
