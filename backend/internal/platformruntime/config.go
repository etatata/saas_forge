package platformruntime

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	ServiceName        string
	Addr               string
	AdminAddr          string
	DatabaseURL        string
	R2Endpoint         string
	R2Bucket           string
	BackupEnabled      bool
	Environment        string
	CookieSecure       bool
	RegistrationPolicy string
}

func (c Config) Validate() error {
	if c.ServiceName == "" {
		return errors.New("service name is required")
	}
	if c.Addr == "" || c.AdminAddr == "" {
		return errors.New("service address is required")
	}
	if c.DatabaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	if c.RegistrationPolicy != "" && c.RegistrationPolicy != "open" && c.RegistrationPolicy != "invite" {
		return errors.New("REGISTRATION_POLICY must be open or invite")
	}
	return nil
}

// ValidateExternalDependencies enforces production-only dependencies that
// cannot be safely replaced by local stubs.
func (c Config) ValidateExternalDependencies(mailConfigured bool, storageConfigured ...bool) error {
	if !strings.EqualFold(c.Environment, "production") {
		return nil
	}
	if c.BackupEnabled && (strings.TrimSpace(c.R2Endpoint) == "" || strings.TrimSpace(c.R2Bucket) == "") {
		return errors.New("production R2 endpoint and bucket are required")
	}
	if !mailConfigured {
		return errors.New("production mail sender is required")
	}
	if c.BackupEnabled && (len(storageConfigured) == 0 || !storageConfigured[0]) {
		return errors.New("production R2 adapter is required")
	}
	return nil
}

func LoadConfig(service string) (Config, error) {
	if service == "" {
		return Config{}, errors.New("service name is required")
	}
	environment := envOr("APP_ENV", "development")
	c := Config{
		ServiceName:        service,
		Addr:               envOr("API_ADDR", ":8080"),
		AdminAddr:          envOr("ADMIN_API_ADDR", ":8081"),
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		R2Endpoint:         os.Getenv("R2_ENDPOINT"),
		R2Bucket:           os.Getenv("R2_BUCKET"),
		Environment:        environment,
		CookieSecure:       strings.EqualFold(environment, "production"),
		RegistrationPolicy: envOr("REGISTRATION_POLICY", "open"),
	}
	if c.RegistrationPolicy != "open" && c.RegistrationPolicy != "invite" {
		return Config{}, errors.New("REGISTRATION_POLICY must be open or invite")
	}
	if raw := strings.TrimSpace(os.Getenv("R2_BACKUP_ENABLED")); raw != "" {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, errors.New("R2_BACKUP_ENABLED must be boolean")
		}
		c.BackupEnabled = enabled
	}
	if raw := strings.TrimSpace(os.Getenv("COOKIE_SECURE")); raw != "" {
		secure, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, errors.New("COOKIE_SECURE must be boolean")
		}
		c.CookieSecure = secure
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c Config) EffectiveCookieSecure() bool {
	return c.CookieSecure || strings.EqualFold(c.Environment, "production")
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
