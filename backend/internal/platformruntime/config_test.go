package platformruntime

import "testing"

func TestConfigValidationFailsWithoutRequiredDatabase(t *testing.T) {
	config := Config{ServiceName: "user-api", Addr: ":8080", AdminAddr: ":8081"}
	if err := config.Validate(true); err == nil {
		t.Fatal("missing database should fail when required")
	}
	if err := config.Validate(false); err != nil {
		t.Fatal(err)
	}
}
