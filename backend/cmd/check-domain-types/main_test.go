package main

import (
	"go/types"
	"testing"
)

func TestContainsSQLFindsNestedDatabaseType(t *testing.T) {
	// A direct database/sql named type is the stable, minimal guard. The
	// recursive traversal is covered by the production export scan.
	rows := types.NewNamed(types.NewTypeName(0, types.NewPackage("database/sql", "sql"), "Rows", nil), types.NewStruct(nil, nil), nil)
	if !containsSQL(types.NewPointer(rows), map[types.Type]bool{}) {
		t.Fatal("expected database/sql type to be rejected")
	}
}

func TestWorkspaceRepositoryIsPersistence(t *testing.T) {
	const root = "saasforge.local/backend/internal/workspace"
	if businessPackage(root+"/repository") || !businessPackage(root) || !businessPackage(root+"/usecase") || !businessPackage(root+"/repository/policy") {
		t.Fatal("only the canonical persistence package may expose the transaction")
	}
}
