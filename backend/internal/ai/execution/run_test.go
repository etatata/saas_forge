package execution

import "testing"

func TestRunRetriesAndSettlesCreditsOnce(t *testing.T) {
	run := Run{ID: "run-1", Status: Queued}
	if err := run.Start("openrouter"); err != nil {
		t.Fatal(err)
	}
	if !run.Fail(true) || run.Status != Queued {
		t.Fatalf("retryable failure did not requeue: %#v", run)
	}
	if err := run.Start("replicate"); err != nil {
		t.Fatal(err)
	}
	if err := run.Complete("provider-run-1"); err != nil {
		t.Fatal(err)
	}
	if !run.CreditsSettled || run.Status != Succeeded {
		t.Fatalf("run was not settled: %#v", run)
	}
}

func TestRunRejectsInvalidTransition(t *testing.T) {
	run := Run{Status: Succeeded}
	if err := run.Start("fal.ai"); err == nil {
		t.Fatal("completed run should not start")
	}
}
