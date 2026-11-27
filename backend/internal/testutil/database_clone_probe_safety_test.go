package testutil_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A probe must reject an inherited business target before any connection or DDL.
func TestDatabaseCloneProbeRejectsUnsafeTargets(t *testing.T) {
	for _, dsn := range []string{
		"postgres://saasforge:local-test-only@production.example:5432/saasforge?sslmode=disable",
		"postgres://saasforge:local-test-only@127.0.0.1:5432/business?sslmode=disable",
		"postgres://saasforge:local-test-only@127.0.0.1/saasforge?sslmode=disable",
		"postgres://saasforge:local-test-only@127.0.0.1:5432/saasforge?sslmode=disable&host=production.example",
		"host=/tmp dbname=saasforge",
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestDatabaseCloneProbe$")
		cmd.Env = probeSafetyEnvironment("TEST_DATABASE_CLONE_PROBE=disposable-script", "TEST_DATABASE_CLONE_OUTPUT="+t.TempDir(), "TEST_DATABASE_URL="+dsn)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "requires the disposable script database") {
			t.Fatalf("unsafe probe target was not rejected before connection: %s", out)
		}
	}
}

func TestDatabaseCloneProbePreservesExistingReport(t *testing.T) {
	dir := t.TempDir()
	report := filepath.Join(dir, "clone-probe.json")
	if err := os.WriteFile(report, []byte("existing evidence\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestDatabaseCloneProbe$")
	cmd.Env = probeSafetyEnvironment("TEST_DATABASE_CLONE_PROBE=disposable-script", "TEST_DATABASE_CLONE_OUTPUT="+dir, "TEST_DATABASE_URL=postgres://saasforge:local-test-only@127.0.0.1:1/saasforge?sslmode=disable")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "new evidence file required") {
		t.Fatalf("existing evidence did not stop the probe: %s", out)
	}
	data, err := os.ReadFile(report)
	if err != nil || string(data) != "existing evidence\n" {
		t.Fatal("existing evidence changed")
	}
}

func TestDatabaseCloneMeasurementRejectsExistingDirectory(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("bash", "../../../scripts/measure-test-database.sh", dir)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "Choose a new output directory") {
		t.Fatalf("existing directory was not rejected before environment access: %s", out)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatal("existing directory changed")
	}
}

func probeSafetyEnvironment(values ...string) []string {
	env := []string{}
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "TEST_DATABASE_") {
			env = append(env, value)
		}
	}
	return append(env, values...)
}
