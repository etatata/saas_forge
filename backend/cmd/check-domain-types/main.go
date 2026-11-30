package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var domains = []string{"kernel", "identity", "workspace", "catalog", "platformconfig", "filevault", "assets", "creation", "workflow", "ai", "media", "billing", "payment", "ops", "monitoring"}

func sqlPackage(pkg *types.Package) bool {
	return pkg != nil && (pkg.Path() == "database/sql" || strings.HasPrefix(pkg.Path(), "database/sql/"))
}

func containsSQL(value types.Type, seen map[types.Type]bool) bool {
	if value == nil || seen[value] {
		return false
	}
	seen[value] = true
	check := func(next types.Type) bool { return containsSQL(next, seen) }
	switch value := value.(type) {
	case *types.Alias:
		if sqlPackage(value.Obj().Pkg()) {
			return true
		}
		for index := 0; index < value.TypeArgs().Len(); index++ {
			if check(value.TypeArgs().At(index)) {
				return true
			}
		}
		for index := 0; index < value.TypeParams().Len(); index++ {
			if check(value.TypeParams().At(index)) {
				return true
			}
		}
		return check(value.Rhs())
	case *types.Named:
		if sqlPackage(value.Obj().Pkg()) {
			return true
		}
		for index := 0; index < value.TypeArgs().Len(); index++ {
			if check(value.TypeArgs().At(index)) {
				return true
			}
		}
		for index := 0; index < value.TypeParams().Len(); index++ {
			if check(value.TypeParams().At(index)) {
				return true
			}
		}
		for index := 0; index < value.NumMethods(); index++ {
			if value.Method(index).Exported() && check(value.Method(index).Type()) {
				return true
			}
		}
		return check(value.Underlying())
	case *types.Pointer:
		return check(value.Elem())
	case *types.Array:
		return check(value.Elem())
	case *types.Slice:
		return check(value.Elem())
	case *types.Chan:
		return check(value.Elem())
	case *types.Map:
		return check(value.Key()) || check(value.Elem())
	case *types.Struct:
		for index := 0; index < value.NumFields(); index++ {
			if check(value.Field(index).Type()) {
				return true
			}
		}
	case *types.Interface:
		value.Complete()
		for index := 0; index < value.NumMethods(); index++ {
			if check(value.Method(index).Type()) {
				return true
			}
		}
		for index := 0; index < value.NumEmbeddeds(); index++ {
			if check(value.EmbeddedType(index)) {
				return true
			}
		}
	case *types.Signature:
		if check(value.Params()) || check(value.Results()) {
			return true
		}
		for index := 0; index < value.TypeParams().Len(); index++ {
			if check(value.TypeParams().At(index)) {
				return true
			}
		}
	case *types.Tuple:
		for index := 0; index < value.Len(); index++ {
			if check(value.At(index).Type()) {
				return true
			}
		}
	case *types.TypeParam:
		return check(value.Constraint())
	case *types.Union:
		for index := 0; index < value.Len(); index++ {
			if check(value.Term(index).Type()) {
				return true
			}
		}
	}
	return false
}

type listedPackage struct {
	ImportPath, Export string
	DepOnly            bool
}

func businessPackage(path string) bool {
	const prefix = "saasforge.local/backend/internal/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	if len(parts) == 2 && parts[0] == "workspace" && parts[1] == "repository" {
		return false
	}
	if len(parts) > 1 && parts[0] == "identity" && parts[1] == "infra" {
		return false
	}
	if len(parts) > 1 && (parts[1] == "store" || parts[1] == "readmodel" || parts[1] == "catalogtest") {
		return false
	}
	return true
}

func exportImporter(patterns []string) (types.Importer, []string, error) {
	args := append([]string{"list", "-deps", "-export", "-json"}, patterns...)
	command := exec.Command("go", args...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		return nil, nil, fmt.Errorf("go list: %w: %s", err, stderr.String())
	}
	paths := map[string]string{}
	var selected []string
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var pkg listedPackage
		if err := decoder.Decode(&pkg); err == io.EOF {
			break
		} else if err != nil {
			return nil, nil, err
		}
		paths[pkg.ImportPath] = pkg.Export
		if !pkg.DepOnly && businessPackage(pkg.ImportPath) {
			selected = append(selected, pkg.ImportPath)
		}
	}
	return importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
		file, ok := paths[path]
		if !ok || file == "" {
			return nil, fmt.Errorf("missing export data for %s", path)
		}
		return os.Open(file)
	}), selected, nil
}

func main() {
	selected := os.Args[1:]
	if len(selected) == 0 {
		selected = domains
	}
	allowed := map[string]bool{}
	for _, domain := range domains {
		allowed[domain] = true
	}
	patterns := make([]string, 0, len(selected))
	for _, domain := range selected {
		if !allowed[domain] {
			fmt.Fprintln(os.Stderr, "unknown domain:", domain)
			os.Exit(2)
		}
		if _, err := os.Stat(filepath.Join("internal", domain)); os.IsNotExist(err) {
			continue
		} else if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		patterns = append(patterns, "./internal/"+domain+"/...")
	}
	if len(patterns) == 0 {
		fmt.Fprintln(os.Stderr, "no implemented domain packages found")
		os.Exit(1)
	}
	imports, packages, err := exportImporter(patterns)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	failed := false
	for _, path := range packages {
		pkg, err := imports.Import(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, name := range pkg.Scope().Names() {
			object := pkg.Scope().Lookup(name)
			if object.Exported() && containsSQL(object.Type(), map[types.Type]bool{}) {
				fmt.Fprintf(os.Stderr, "%s.%s: SQL type exposed through domain API\n", path, name)
				failed = true
			}
		}
	}
	if failed {
		os.Exit(1)
	}
}
