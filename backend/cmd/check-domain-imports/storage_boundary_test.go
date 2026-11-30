package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the same CLI used by the repository guard against isolated source
// trees. Each rejected fixture has exactly one intended violation.
func TestProjectStorageBoundaryCLI(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "check-domain-imports")
	if output, e := exec.Command("go", "build", "-o", exe, ".").CombinedOutput(); e != nil {
		t.Fatalf("build checker: %s: %v", output, e)
	}
	type fixture struct{ name, path, source, diagnostic string }
	fixtures := []fixture{
		{"user-file-usecase", "httpapi/user/file.go", `import _ "saasforge.local/backend/internal/filevault/usecase"`, ""},
		{"user-file-port", "httpapi/user/file.go", `import _ "saasforge.local/backend/internal/filevault/port"`, ""},
		{"admin-config", "httpapi/admin/storage.go", `import _ "saasforge.local/backend/internal/platformconfig"`, ""},
		{"runtime-store-construction", "platformruntime/modules.go", `import _ "saasforge.local/backend/internal/platformconfig/store"`, ""},
		{"runtime-handler-cannot-create-store", "platformruntime/router.go", `import _ "saasforge.local/backend/internal/platformconfig/store"`, "forbidden platformruntime dependency"},
		{"canonical-workspace-membership", "workspace/repository/file_access.go", `import _ "github.com/jackc/pgx/v5"`, ""},
		{"workspace-domain-cannot-open-db", "workspace/file_access.go", `import _ "github.com/jackc/pgx/v5"`, "requires persistence adapter"},
		{"workspace-repository-cannot-write-storage", "workspace/repository/file_access.go", `const query="UPDATE project_file_uploads SET state='done'"`, "table write project_file_uploads"},
		{"registry-file-port", "platformconfig/registry.go", `import _ "saasforge.local/backend/internal/filevault/port"`, ""},
		{"config-store-file-port", "platformconfig/store/gate.go", `import _ "saasforge.local/backend/internal/filevault/port"`, ""},
		{"user-cannot-load-bucket", "httpapi/user/file.go", `import _ "saasforge.local/backend/internal/filevault/storage"`, "dependency filevault/storage"},
		{"admin-cannot-load-store", "httpapi/admin/storage.go", `import _ "saasforge.local/backend/internal/platformconfig/store"`, "dependency platformconfig/store"},
		{"config-cannot-load-sdk", "platformconfig/store/gate.go", `import _ "saasforge.local/backend/internal/filevault/storage"`, "forbidden platformconfig dependency"},
		{"config-cannot-load-file-repository", "platformconfig/store/gate.go", `import _ "saasforge.local/backend/internal/filevault/store"`, "forbidden platformconfig dependency"},
		{"other-config-code-cannot-acquire-file-port", "platformconfig/unrelated.go", `import _ "saasforge.local/backend/internal/filevault/port"`, "forbidden platformconfig dependency"},
	}
	for _, tbl := range []struct{ name, owner, other string }{{"project_file_uploads", "filevault", "platformconfig"}, {"project_storage_cutover", "platformconfig", "filevault"}, {"project_storage_operations", "platformconfig", "filevault"}} {
		sql := "const query = \"UPDATE " + tbl.name + " SET state='done'\""
		fixtures = append(fixtures, fixture{tbl.name + "-owner", tbl.owner + "/store/example.go", sql, ""}, fixture{tbl.name + "-foreign", tbl.other + "/store/example.go", sql, "table write " + tbl.name + " (owner " + tbl.owner + ")"})
	}
	for _, tc := range fixtures {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			p := filepath.Join(root, "backend", "internal", tc.path)
			if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(p, []byte("package example\n"+tc.source+"\n"), 0644); e != nil {
				t.Fatal(e)
			}
			out, err := exec.Command(exe, root).CombinedOutput()
			if tc.diagnostic == "" {
				if err != nil {
					t.Fatalf("legitimate boundary rejected: %s", out)
				}
				return
			}
			if err == nil || !strings.Contains(string(out), tc.diagnostic) {
				t.Fatalf("expected %q rejection, got %q (%v)", tc.diagnostic, out, err)
			}
		})
	}
}
