package assets

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAssetsDomainUsesSemanticPorts(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			name, _ := strconv.Unquote(imp.Path.Value)
			if name == "database/sql" || name == "dianying.local/backend/internal/database" || strings.Contains(name, "/store") || strings.Contains(name, "/readmodel") {
				t.Errorf("domain %s imports persistence %s", path, name)
			}
		}
	}
}
