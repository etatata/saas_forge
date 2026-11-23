package platformconfig

import (
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestPlatformConfigBusinessPackageHasNoSQLOrConcretePersistenceDependency(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), entry.Name(), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if path == "database/sql" || strings.HasPrefix(path, "database/sql/") || path == "dianying.local/backend/internal/database" || strings.HasPrefix(path, "dianying.local/backend/internal/platformconfig/store") {
				t.Errorf("%s: concrete persistence dependency in platformconfig: %s", entry.Name(), path)
			}
		}
	}
}
