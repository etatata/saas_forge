package platformruntime

import (
	"errors"
	"os"
)

type Config struct {
	ServiceName string
	Addr        string
	AdminAddr   string
	DatabaseURL string
	R2Endpoint  string
	R2Bucket    string
}

func LoadConfig(service string) (Config, error) {
	if service == "" {
		return Config{}, errors.New("service name is required")
	}
	c := Config{
		ServiceName: service,
		Addr:        envOr("API_ADDR", ":8080"),
		AdminAddr:   envOr("ADMIN_API_ADDR", ":8081"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		R2Endpoint:  os.Getenv("R2_ENDPOINT"),
		R2Bucket:    os.Getenv("R2_BUCKET"),
	}
	return c, nil
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
