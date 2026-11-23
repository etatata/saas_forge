package main

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSQLLeakTraversalFindsAliasEmbeddingAndCallbacks(t *testing.T) {
	for _, test := range []struct {
		name, decl string
		want       bool
	}{
		{"alias", "type Public = sql.Tx", true},
		{"embedded", "type Public struct { *sql.Tx }", true},
		{"callback", "type Public interface { Run(func() *sql.Rows) error }", true},
		{"nested-map", "type Public map[string][]func() *sql.Row", true},
		{"alias-in-callback", "type Connection = sql.Tx; type Public struct { Run func() *Connection }", true},
		{"private-wrapper-alias", "type hidden struct { db *sql.DB }; type Public = hidden", true},
		{"embedded-interface-callback", "type hidden interface { Bind(func(sql.Row) error) }; type Public interface { hidden }", true},
		{"private-field", "type Public struct { pool *sql.DB }", true},
		{"method", "type Public struct{}; func (Public) Open() *sql.Conn { return nil }", true},
		{"generic-constraint", "type Public[T interface { ~[]*sql.Tx }] struct { Value T }", true},
		{"generic-alias-constraint", "type Public[T interface { ~[]*sql.Tx }] = struct{}", true},
		{"erased-alias-argument", "type erased[T any] = struct{}; type Public = erased[*sql.Tx]", true},
		{"recursive-leak", "type Public struct { Next *Public; Connection *sql.DB }", true},
		{"method-hidden-result", "type hidden struct { db *sql.DB }; type Public struct{}; func (Public) Read() hidden { return hidden{} }", true},
		{"semantic", "type Public interface { Read(string) (string,error) }", false},
		{"recursive", "type Public struct { Next *Public; Values []string }", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fileSet := token.NewFileSet()
			file, err := parser.ParseFile(fileSet, "fixture.go", "package fixture; import \"database/sql\"; var _ sql.IsolationLevel; "+test.decl, 0)
			if err != nil {
				t.Fatal(err)
			}
			cfg := types.Config{Importer: importer.Default()}
			pkg, err := cfg.Check("fixture", fileSet, []*ast.File{file}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := containsSQL(pkg.Scope().Lookup("Public").Type(), map[types.Type]bool{}); got != test.want {
				t.Fatalf("SQL leakage=%v want=%v", got, test.want)
			}
		})
	}
}

func TestExportScanSelectsBusinessPackagesAndResolvesIndirectSQL(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"go.mod":                              "module dianying.local/backend\n\ngo 1.25.0\n",
		"internal/kernel/public.go":           "package kernel; type Public interface { Read(string)(string,error) }\n",
		"internal/kernel/business/public.go":  "package business; import \"database/sql\"; type hidden struct { Run func() *sql.Tx }; type Public = hidden\n",
		"internal/kernel/store/public.go":     "package store; import \"database/sql\"; type Public struct { Tx *sql.Tx }\n",
		"internal/kernel/readmodel/public.go": "package readmodel; import \"database/sql\"; type Public struct { Tx *sql.Tx }\n",
	}
	for path, source := range files {
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	imports, selected, err := exportImporter([]string{"./internal/kernel/..."})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(selected)
	if !slices.Equal(selected, []string{"dianying.local/backend/internal/kernel", "dianying.local/backend/internal/kernel/business"}) {
		t.Fatalf("selected packages: %v", selected)
	}
	for _, path := range selected {
		pkg, err := imports.Import(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := containsSQL(pkg.Scope().Lookup("Public").Type(), map[types.Type]bool{}); got != (path == "dianying.local/backend/internal/kernel/business") {
			t.Fatalf("exported SQL leak %s: %v", path, got)
		}
	}
}

func TestBusinessPackageSelectionIncludesBusinessSubpackages(t *testing.T) {
	for _, test := range []struct {
		path string
		want bool
	}{
		{"dianying.local/backend/internal/assets", true},
		{"dianying.local/backend/internal/assets/business/nested", true},
		{"dianying.local/backend/internal/assets/facts", true},
		{"dianying.local/backend/internal/assets/store/systemlibrary", false},
		{"dianying.local/backend/internal/assets/readmodel/mentions", false},
		{"dianying.local/backend/internal/catalog/catalogtest", false},
		{"dianying.local/backend/internal/identity/infra", false},
		{"dianying.local/backend/internal/identity/infra/nested", false},
		{"dianying.local/backend/internal/assets/infra", true},
		{"database/sql", false},
	} {
		if got := businessPackage(test.path); got != test.want {
			t.Errorf("%s selected=%v want=%v", test.path, got, test.want)
		}
	}
}
