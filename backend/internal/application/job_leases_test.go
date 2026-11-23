package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func leasedJobFixture(t *testing.T) (admissionFixture, *workflow.Leases) {
	t.Helper()
	f, req, _, _ := confirmationFixture(t)
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "lease-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "lease-confirm"); err != nil {
		t.Fatal(err)
	}
	return f, workflowstore.NewLeases(f.transactions)
}
func TestJobLeaseExpiresCannotHeartbeatAndOldOwnerCannotPublish(t *testing.T) {
	f, leases := leasedJobFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	routes := []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}
	first, found, err := leases.Claim(ctx, identity.NewID(), routes, 250*time.Millisecond)
	if err != nil || !found || first.Fence != 1 {
		t.Fatal("initial job not leased", first, found, err)
	}
	for {
		var expired bool
		if err := f.db.QueryRowContext(ctx, `SELECT clock_timestamp()>=$1`, first.LeaseUntil).Scan(&expired); err != nil {
			t.Fatal(err)
		}
		if expired {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if _, err := leases.Heartbeat(ctx, first.Proof(), time.Second); !errors.Is(err, workflow.ErrLeaseLost) {
		t.Fatal("expired owner revived its lease", err)
	}
	second, found, err := leases.Claim(ctx, identity.NewID(), routes, 30*time.Second)
	if err != nil || !found || second.Fence != 2 || second.JobID != first.JobID {
		t.Fatal("expired job not taken over", second, found, err)
	}
	in := workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}
	if _, err := leases.Complete(ctx, first.Proof(), in); !errors.Is(err, workflow.ErrLeaseLost) {
		t.Fatal("old owner published a result", err)
	}
	result, err := leases.Complete(ctx, second.Proof(), in)
	if err != nil || result.ID != in.ID || result.Fence != 2 {
		t.Fatal("current result failed", result, err)
	}
	if again, err := leases.Complete(ctx, second.Proof(), in); err != nil || again.ID != result.ID {
		t.Fatal("completion receipt not recoverable", again, err)
	}
	in.ID = identity.NewID()
	if _, err := leases.Complete(ctx, second.Proof(), in); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("another completion action replaced history", err)
	}
	var results, events int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_job_results),(SELECT count(*) FROM workflow_outbox WHERE kind='job_result')`).Scan(&results, &events); err != nil {
		t.Fatal(err)
	}
	if results != 1 || events != 1 {
		t.Fatal("duplicate/late publication", results, events)
	}
}
