package platformruntime

import (
	"context"
	"os"
	"saasforge.local/backend/internal/filevault/port"
	"testing"
)

// TEST_DATABASE_URL points at an explicitly migrated, isolated test database.
// Building the cloud SDKs never connects to a cloud endpoint.
func TestProjectStorageOnlyProductionProcesses(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	t.Setenv("RESEND_API_KEY", "test-only")
	t.Setenv("RESEND_FROM_EMAIL", "test@example.test")
	t.Setenv("ADMIN_AUTH_KEY", "")
	for _, name := range []string{"R2_ENDPOINT", "R2_BUCKET", "R2_ACCESS_KEY_ID", "R2_SECRET_ACCESS_KEY"} {
		t.Setenv(name, "")
	}
	for _, svc := range []string{"user-api", "worker"} {
		for _, provider := range []port.ProjectConfig{
			{Provider: "s3", Region: "us-west-2", Endpoint: "https://s3.us-west-2.amazonaws.com"}, {Provider: "oss", Region: "cn-beijing", Endpoint: "https://oss-cn-beijing.aliyuncs.com"}, {Provider: "r2", Region: "auto", Endpoint: "https://account.r2.cloudflarestorage.com"}} {
			t.Run(svc+"/"+provider.Provider, func(t *testing.T) {
				cfg := Config{ServiceName: svc, Environment: "production", DatabaseURL: dsn}
				r, err := NewRuntime(context.Background(), cfg)
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				if err = r.Ready(context.Background()); err != nil {
					t.Fatal(err)
				}
				provider.Bucket = "project-files"
				provider.AccessKeyID = "test-only"
				provider.SecretAccessKey = "test-only"
				b, err := r.Modules.ProjectFiles(provider)
				if err != nil || b.Provider() != provider.Provider || r.Modules.R2 != nil {
					t.Fatalf("wrong provider or coupled backup: %v", err)
				}
				r.Config.BackupEnabled = true
				if r.Ready(context.Background()) == nil {
					t.Fatal("missing enabled backup accepted")
				}
			})
		}
	}
}
