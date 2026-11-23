package queue

import "testing"

func TestQueueDeduplicatesJobs(t *testing.T) {
	q := New()
	job := Job{ID: "1", Kind: "ai", IdempotencyKey: "run-1"}
	if err := q.Enqueue(job); err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(job); err != nil {
		t.Fatal(err)
	}
	if _, ok := q.Next(); !ok {
		t.Fatal("expected queued job")
	}
	if _, ok := q.Next(); ok {
		t.Fatal("duplicate job should not be queued")
	}
}

func TestQueueRequeuesRetryableJobs(t *testing.T) {
	q := New()
	job := Job{ID: "1", Kind: "email", IdempotencyKey: "mail-1", Failure: Retryable}
	if err := q.Enqueue(job); err != nil {
		t.Fatal(err)
	}
	current, ok := q.Next()
	if !ok || !q.Requeue(current) {
		t.Fatal("retryable job should be requeued")
	}
	current, ok = q.Next()
	if !ok || current.Attempts != 1 {
		t.Fatalf("unexpected retry: %#v", current)
	}
	if q.Requeue(Job{Attempts: 3, Failure: Retryable}) {
		t.Fatal("exhausted job should not be requeued")
	}
}
