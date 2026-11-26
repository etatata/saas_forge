package bootstrap

import "testing"

func TestConfiguredR2RequiresCompleteCredentials(t *testing.T) {
	t.Setenv("R2_ENDPOINT", "https://account.r2.cloudflarestorage.com")
	t.Setenv("R2_BUCKET", "private-assets")
	t.Setenv("R2_ACCESS_KEY_ID", "")
	t.Setenv("R2_SECRET_ACCESS_KEY", "")
	if _, err := configuredR2(); err == nil {
		t.Fatal("R2 should reject missing credentials")
	}
}

func TestConfiguredR2BuildsProviderNeutralRemote(t *testing.T) {
	t.Setenv("R2_ENDPOINT", "https://account.r2.cloudflarestorage.com")
	t.Setenv("R2_BUCKET", "private-assets")
	t.Setenv("R2_ACCESS_KEY_ID", "access-key")
	t.Setenv("R2_SECRET_ACCESS_KEY", "secret-key")
	remote, err := configuredR2()
	if err != nil {
		t.Fatal(err)
	}
	if remote == nil || remote.Provider() != "r2" {
		t.Fatalf("unexpected R2 remote: %#v", remote)
	}
	location, err := remote.Location("00000000-0000-0000-0000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if location.Provider != "r2" || location.Bucket != "private-assets" || location.Region != "auto" {
		t.Fatalf("unexpected R2 location: %#v", location)
	}
}
