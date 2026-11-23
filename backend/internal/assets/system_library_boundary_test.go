package assets

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

func TestSystemLibraryUsesSemanticTransactions(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "system_library.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		if path == "database/sql" || path == "dianying.local/backend/internal/database" || strings.HasPrefix(path, "dianying.local/backend/internal/assets/store") {
			t.Errorf("concrete persistence dependency in system library: %s", path)
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := selector.X.(*ast.Ident)
		if ok && pkg.Name == "identity" && (selector.Sel.Name == "TxPort" || selector.Sel.Name == "Service") {
			t.Errorf("concrete identity persistence dependency: identity.%s", selector.Sel.Name)
		}
		return true
	})
}
