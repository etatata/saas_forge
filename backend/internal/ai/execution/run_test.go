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

func TestRunDeduplicatesWebhookAndAcceptsPollRecovery(t *testing.T) {
	run := Run{ID: "run-2", Status: Queued}
	if err := run.Start("fal.ai"); err != nil {
		t.Fatal(err)
	}
	if !run.ApplyWebhook("evt-1", "running", "provider-1") {
		t.Fatal("first webhook should apply")
	}
	if run.ApplyWebhook("evt-1", "succeeded", "provider-1") {
		t.Fatal("duplicate webhook should be ignored")
	}
	run.ApplyPoll("succeeded", "provider-1")
	if run.Status != Succeeded {
		t.Fatalf("poll did not recover run: %#v", run)
	}
}

func TestUnknownRunCanRecoverFromProviderPoll(t *testing.T) {
	run := Run{ID: "run-3", Status: Queued}
	if err := run.Start("replicate"); err != nil {
		t.Fatal(err)
	}
	run.ApplyPoll("unknown", "provider-3")
	run.RecoverFromPoll("succeeded", "provider-3")
	if run.Status != Succeeded {
		t.Fatalf("unknown run did not recover: %#v", run)
	}
}
