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

func TestProductionDependenciesRequireEnabledBackupAndMail(t *testing.T) {
	config := Config{Environment: "production", BackupEnabled: true}
	if err := config.ValidateExternalDependencies(false); err == nil {
		t.Fatal("production readiness should require R2 and mail configuration")
	}
	config.R2Endpoint = "https://account.r2.cloudflarestorage.com"
	config.R2Bucket = "private-assets"
	if err := config.ValidateExternalDependencies(false, true); err == nil {
		t.Fatal("production readiness should require a configured mail sender")
	}
	if err := config.ValidateExternalDependencies(true, false); err == nil {
		t.Fatal("production readiness should require a configured R2 adapter")
	}
	if err := config.ValidateExternalDependencies(true, true); err != nil {
		t.Fatal(err)
	}
}

func TestDevelopmentDependenciesCanUseStubs(t *testing.T) {
	if err := (Config{Environment: "development"}).ValidateExternalDependencies(false); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfigDefaultsToOpenRegistrationAndAcceptsInviteMode(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/saasforge")
	t.Setenv("REGISTRATION_POLICY", "invite")
	config, err := LoadConfig("user-api")
	if err != nil {
		t.Fatal(err)
	}
	if config.RegistrationPolicy != "invite" {
		t.Fatalf("registration policy = %q", config.RegistrationPolicy)
	}
	t.Setenv("REGISTRATION_POLICY", "")
	config, err = LoadConfig("user-api")
	if err != nil {
		t.Fatal(err)
	}
	if config.RegistrationPolicy != "open" {
		t.Fatalf("default registration policy = %q", config.RegistrationPolicy)
	}
}

func TestLocalCookiesAreNotSecureByDefault(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/saasforge")
	t.Setenv("APP_ENV", "local")
	t.Setenv("COOKIE_SECURE", "")
	config, err := LoadConfig("user-api")
	if err != nil {
		t.Fatal(err)
	}
	if config.EffectiveCookieSecure() {
		t.Fatal("local HTTP cookies should not be Secure by default")
	}
}

func TestProductionProjectFilesDoNotRequireAnUnconfiguredBackup(t *testing.T) {
	for _, service := range []string{"user-api", "admin-api", "worker"} {
		cfg := Config{ServiceName: service, Environment: "production"}
		if err := cfg.ValidateExternalDependencies(true, false); err != nil {
			t.Errorf("%s: %v", service, err)
		}
	}
}
