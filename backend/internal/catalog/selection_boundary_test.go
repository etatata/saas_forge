package catalog

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestCatalogBusinessPackageUsesSemanticPorts(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if path == "database/sql" || strings.HasPrefix(path, "database/sql/") || strings.HasPrefix(path, "dianying.local/backend/internal/catalog/readmodel") || strings.HasPrefix(path, "dianying.local/backend/internal/catalog/store") || path == "dianying.local/backend/internal/database" {
				t.Errorf("%s: concrete persistence dependency in catalog: %s", name, path)
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := selector.X.(*ast.Ident)
			if ok && pkg.Name == "identity" && selector.Sel.Name == "Service" {
				t.Errorf("%s: catalog depends on concrete identity service", name)
			}
			return true
		})
	}
}
