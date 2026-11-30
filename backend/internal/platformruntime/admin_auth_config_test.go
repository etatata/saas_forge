package platformruntime

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestAdminAuthRuntimeConfiguration(t *testing.T) {
	t.Setenv("USER_ORIGIN", "https://user.example.test")
	t.Setenv("ADMIN_ORIGIN", "https://admin.example.test")
	t.Setenv("ADMIN_OPERATOR_REF", "local-test-operator")
	for _, key := range []string{"", "incorrect", base64.StdEncoding.EncodeToString([]byte("too short"))} {
		t.Setenv("ADMIN_AUTH_KEY", key)
		if _, err := adminIdentityConfig(nil); err == nil {
			t.Fatal("expected a stable 32-byte encryption key")
		}
	}
	t.Setenv("ADMIN_AUTH_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32))))
	cfg, err := adminIdentityConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Key) != 32 || cfg.UserOrigin != "https://user.example.test" || cfg.AdminOrigin != "https://admin.example.test" || cfg.OperatorRef != "local-test-operator" {
		t.Fatal("the configured audience and operator must reach the identity service")
	}
}
