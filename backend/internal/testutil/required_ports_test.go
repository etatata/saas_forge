package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Compile an external consumer so that omitted safety capabilities must be
// rejected by the public domain signatures, before a transaction can run.
func TestRequiredDomainPortsRejectIncompleteConsumers(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	mod = []byte(strings.Replace(string(mod), "module dianying.local/backend", "module dianying.local/backend/portcontract", 1) + "\nrequire dianying.local/backend v0.0.0\nreplace dianying.local/backend => " + root + "\n")
	sum, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"go.mod": mod, "go.sum": sum} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	const source = `package portcontract
import (
 "context"
 "dianying.local/backend/internal/billing"
 "dianying.local/backend/internal/creation"
 "dianying.local/backend/internal/identity"
 "dianying.local/backend/internal/workflow"
)
func incompleteOutcome(s creation.TaskOutcomeStore) {
 _, _ = creation.RecordTaskOutcomeTx(context.Background(), s, creation.ExecutionScope{}, creation.TaskExecutionFacts{})
}
func incompleteExecution(s workflow.LeaseStore) {
 _ = workflow.RequireExecutionIdentityTx(context.Background(), s, workflow.LeasedJob{})
}
func incompleteHistory(s interface {
 billing.Store
 HasReservationProtection(context.Context, string) (bool, error)
 RequiresScopedGenerationSettlement(context.Context, string, string) (bool, error)
}) { var _ billing.GenerationSettlementStore = s }
func incompleteProtection(s interface {
 billing.Store
 ReadSettlementHistory(context.Context, string, string, string) ([]billing.SettlementReceipt, error)
 RequiresScopedGenerationSettlement(context.Context, string, string) (bool, error)
}) { var _ billing.GenerationSettlementStore = s }
func incompleteScopedFunding(s interface {
 billing.Store
 ReadSettlementHistory(context.Context, string, string, string) ([]billing.SettlementReceipt, error)
 HasReservationProtection(context.Context, string) (bool, error)
}) { var _ billing.GenerationSettlementStore = s }
func incompleteRefund(s interface {
 billing.Store
 ReturnAllocation(context.Context, string, int64) error
 AppendSettlementLedger(context.Context, string, billing.LedgerWrite, []billing.SettlementPosting) error
 LinkSettlementReturn(context.Context, string, string, string, []billing.SettlementPosting) error
}) { var _ billing.SettlementRefundStore = s }
func incompleteDocument(s interface {
 creation.ProjectStore
 ReadDocument(context.Context, string, string, bool) (creation.StoryboardDocument, error)
 WriteDocument(context.Context, string, string, string, creation.StoryboardDocument, int64) error
 InsertDocumentVersion(context.Context, string, string, creation.StoryboardDocument) error
 ReadDocumentVersion(context.Context, string, string, string) (creation.StoryboardDocument, error)
 CheckDocumentAlignmentSources(context.Context, identity.Session, string, string, creation.StoryboardContent) error
}) {
 creation.New(nil, nil).WithDocumentTransactions(func(_ context.Context, _ identity.Session, _ string, fn func(creation.DocumentStore) error) error { return fn(s) })
}
func incompleteAlignment(s interface {
 creation.ProjectStore
 ReadDocument(context.Context, string, string, bool) (creation.StoryboardDocument, error)
 WriteDocument(context.Context, string, string, string, creation.StoryboardDocument, int64) error
 InsertDocumentVersion(context.Context, string, string, creation.StoryboardDocument) error
 ReadDocumentVersion(context.Context, string, string, string) (creation.StoryboardDocument, error)
 CheckDocumentReferences(context.Context, identity.Session, string, string, creation.StoryboardContent, bool) error
}) {
 creation.New(nil, nil).WithDocumentTransactions(func(_ context.Context, _ identity.Session, _ string, fn func(creation.DocumentStore) error) error { return fn(s) })
}
`
	if err := os.WriteFile(filepath.Join(dir, "ports.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-run", "^$", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOFLAGS=-mod=readonly")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("consumers without closure or deferral facts still compile")
	}
	for _, method := range []string{"TaskScopeClosed", "FindJobDeferral", "ReadSettlementHistory", "HasReservationProtection", "RequiresScopedGenerationSettlement", "ReadSettlementPostings", "CheckDocumentReferences", "CheckDocumentAlignmentSources"} {
		if !strings.Contains(string(out), "missing method "+method) {
			t.Fatalf("expected missing %s capability, got: %s", method, out)
		}
	}
}
