package storage

import (
	"errors"
	"testing"
)

func routingBackends() map[string]Backend {
	return map[string]Backend{
		"oss": {ID: "oss", Provider: "aliyun_oss"},
		"r2":  {ID: "r2", Provider: "cloudflare_r2"},
	}
}

func TestRoutingVersionResolvesLanguageBeforeGlobalDefault(t *testing.T) {
	v := RoutingVersion{Version: 3, DefaultBackend: "r2", BackupBackend: "oss", LanguageRoutes: []LanguageRoute{{Language: "zh-CN", BackendID: "oss"}}}
	if err := v.Validate(routingBackends()); err != nil {
		t.Fatal(err)
	}
	zh, err := v.Resolve(" zh-cn ")
	if err != nil || zh.Primary != "oss" || zh.Backup != "r2" || zh.Language != "zh-cn" || zh.Version != 3 {
		t.Fatalf("language route did not override default: %#v %v", zh, err)
	}
	en, err := v.Resolve("en-US")
	if err != nil || en.Primary != "r2" || en.Backup != "oss" {
		t.Fatalf("global route was not used: %#v %v", en, err)
	}
}

func TestRoutingVersionRejectsDuplicateOrUnknownLanguageRules(t *testing.T) {
	for _, v := range []RoutingVersion{
		{Version: 1, DefaultBackend: "r2", LanguageRoutes: []LanguageRoute{{Language: "en", BackendID: "oss"}, {Language: "EN", BackendID: "r2"}}},
		{Version: 1, DefaultBackend: "r2", LanguageRoutes: []LanguageRoute{{Language: "en", BackendID: "missing"}}},
		{Version: 1, DefaultBackend: "r2", BackupBackend: "r2"},
	} {
		if err := v.Validate(routingBackends()); !errors.Is(err, ErrConfig) {
			t.Fatalf("unsafe route accepted: %#v %v", v, err)
		}
	}
	local := routingBackends()
	local["local"] = Backend{ID: "local", Provider: "local-development"}
	if err := (RoutingVersion{Version: 1, DefaultBackend: "local"}).Validate(local); !errors.Is(err, ErrConfig) {
		t.Fatal("local-development backend accepted as production route")
	}
}

func TestRoutingRegistryPublishAndRollbackKeepCurrentOnProbeFailure(t *testing.T) {
	registry := &RoutingRegistry{}
	first := RoutingVersion{Version: 1, DefaultBackend: "oss", BackupBackend: "r2"}
	if err := registry.Publish(first, routingBackends(), func(Route) error { return nil }); err != nil {
		t.Fatal(err)
	}
	second := RoutingVersion{Version: 2, DefaultBackend: "r2", BackupBackend: "oss", LanguageRoutes: []LanguageRoute{{Language: "en", BackendID: "r2"}}}
	if err := registry.Publish(second, routingBackends(), func(Route) error { return ErrUnavailable }); !errors.Is(err, ErrUnavailable) || registry.Current.Version != 1 {
		t.Fatalf("failed publish changed current route: %#v %v", registry.Current, err)
	}
	if err := registry.Publish(second, routingBackends(), func(Route) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := registry.Rollback(); err != nil || registry.Current.Version != 1 || len(registry.History) != 0 {
		t.Fatalf("rollback did not restore previous version: %#v %v", registry.Current, err)
	}
}
