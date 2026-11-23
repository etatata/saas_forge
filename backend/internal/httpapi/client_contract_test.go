package httpapi

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestSharedAPIClientConsumesActualHTTPContractResponses(t *testing.T) {
	h := newAdminHarness(t)
	_, _ = h.merchant()
	admin := h.admin("http-contract-client-admin@example.test", "catalog.read", "catalog.configure", "finance.configure")
	// Initial fixture provisioning consumed its TOTP; the real client performs
	// a new HTTP login in the next synthetic clock window.
	*h.now = h.now.Add(30 * time.Second)
	code, e := totp.GenerateCode(admin.secret, *h.now)
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewServer(h.router)
	defer server.Close()
	script, e := filepath.Abs("../../../scripts/contracts/client-response.mjs")
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "--experimental-strip-types", script)
	cmd.Env = append(os.Environ(), "TEST_HTTP_CONTRACT_BASE="+server.URL, "TEST_HTTP_CONTRACT_TOTP="+code)
	raw, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("shared client against actual HTTP failed: %v\n%s", e, raw)
	}
	if !strings.Contains(string(raw), "SHARED_CLIENT_CONTRACT_PASS ") {
		t.Fatal("shared client did not finish actual response assertions")
	}
	t.Log(strings.TrimSpace(string(raw)))
}
