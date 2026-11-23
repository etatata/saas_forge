package accesspolicy

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/goccy/go-yaml"
)

// The assembled fixed policy must match the machine contract. A new domain
// capability missing from either side fails this guard rather than becoming a
// process-specific or client-only permission.
func TestAssembledPolicyMatchesOpenAPI(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../contracts/openapi/openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Components struct {
			Schemas map[string]struct {
				Enum []string `yaml:"enum"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &document); err != nil {
		t.Fatal("invalid generated OpenAPI", err)
	}
	expected := document.Components.Schemas["AdminPermission"].Enum
	actual := All()
	slices.Sort(actual)
	slices.Sort(expected)
	if len(expected) == 0 || !slices.Equal(actual, expected) {
		t.Fatalf("assembled permissions %v do not match contract %v", actual, expected)
	}
	for i, p := range actual {
		if p == "*" || p == "" || (i > 0 && actual[i-1] == p) {
			t.Fatalf("invalid fixed permission %q", p)
		}
	}
}
