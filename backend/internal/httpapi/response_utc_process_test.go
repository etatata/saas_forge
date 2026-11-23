package httpapi

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Driver scan locations depend on the process timezone. Run the existing real
// HTTP/database scenarios in a non-UTC process even on UTC CI hosts.
func TestHTTPResponsesStayUTCInNonUTCProcess(t *testing.T) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("disposable PostgreSQL required")
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^(TestOperationParameterHTTPPermissionsHistoryAndErrors|TestTierPricingHTTPGuardsDraftsAndMarginPublication|TestSharedAPIClientConsumesActualHTTPContractResponses|TestTemplateContractsPreserveIncompleteDraftsAndHotWindowInstants)$", "-test.count=1", "-test.v")
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "TZ=") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "TZ=Asia/Shanghai")
	raw, e := cmd.CombinedOutput()
	if e != nil {
		lines := []string{}
		for _, l := range strings.Split(string(raw), "\n") {
			if strings.Contains(l, "HTTP contract ") || strings.HasPrefix(l, "--- FAIL:") {
				lines = append(lines, l)
			}
		}
		t.Fatalf("non-UTC HTTP contract process failed: %v\n%s", e, strings.Join(lines, "\n"))
	}
}
