package platformruntime

import "testing"

func TestConfigValidationFailsWithoutRequiredDatabase(t *testing.T) {
	config := Config{ServiceName: "user-api", Addr: ":8080", AdminAddr: ":8081"}
	if err := config.Validate(); err == nil {
		t.Fatal("missing database should fail when required")
	}
}

func TestLoadConfigRequiresDatabaseAndUsesServiceAddress(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("API_ADDR", "127.0.0.1:18080")
	t.Setenv("ADMIN_API_ADDR", "127.0.0.1:18081")
	if _, err := LoadConfig("user-api"); err == nil {
		t.Fatal("missing database should fail API startup")
	}

	t.Setenv("DATABASE_URL", "postgres://saasforge:secret@127.0.0.1:5432/saasforge?sslmode=disable")
	config, err := LoadConfig("admin-api")
	if err != nil {
		t.Fatal(err)
	}
	if config.Addr != "127.0.0.1:18080" || config.AdminAddr != "127.0.0.1:18081" {
		t.Fatalf("unexpected addresses: %#v", config)
	}
}
