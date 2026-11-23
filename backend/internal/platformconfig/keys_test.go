package platformconfig

import (
	"testing"
)

// Changing a caller's view must never change publication validation, including
// concurrent validation performed by a different API process.
func TestCallerCannotChangeParameterAllowlist(t *testing.T) {
	keys := Keys()
	for i := range keys {
		keys[i] = "unknown_parameter"
	}
	if err := ValidateParameter("minimum_margin_ratio", []byte(`0.3`)); err != nil {
		t.Fatalf("caller changed publication allowlist: %v", err)
	}
}
