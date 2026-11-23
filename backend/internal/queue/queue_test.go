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
