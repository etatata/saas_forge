package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/creation"
	creationreadmodel "dianying.local/backend/internal/creation/readmodel"
	"dianying.local/backend/internal/kernel"
)

func TestProviderTimingRetainsRegisteredPermitWhenAttemptClockIsAhead(t *testing.T) {
	f, in := attemptFixture(t)
	ctx := context.Background()
	workerTime := jobTimingClock(t, f).Add(time.Hour)
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		attempt, err := ai.PrepareAttemptTx(ctx, store, in, workerTime)
		if err != nil {
			return err
		}
		permit, err := ai.BeginSubmissionTx(ctx, store, f.wid, attempt.ID, workerTime)
		if err == nil && !permit {
			t.Fatal("failed to issue the synthetic permit")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	cutoff := jobTimingClock(t, f)
	facts := readNativeProviderTiming(t, f, in.RunID, cutoff)
	if !cutoff.Before(workerTime) || len(facts) != 1 || facts[0].SubmissionState != "submitting" {
		t.Fatalf("database cutoff lost the committed permit: %+v", facts)
	}
	if _, complete := ai.ReconstructProviderWait(facts, cutoff); complete {
		t.Fatal("the registered permit cannot establish an exact wait")
	}
}

// Break caught: process restarts and competing transactions may not obtain two
// permits for one paid request, even though neither has an external ID yet.
func TestSubmissionPermitPersistsAcrossTransactionsAndRollback(t *testing.T) {
	f, in := attemptFixture(t)
	a, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	tx, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	ok, e := ai.BeginSubmissionTx(ctx, aistore.New(tx), f.wid, a.ID, f.now())
	if e != nil || !ok {
		t.Fatal(ok, e)
	}
	if e = tx.Rollback(); e != nil {
		t.Fatal(e)
	}
	for n := 0; n < 2; n++ {
		e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			got, e := ai.BeginSubmissionTx(ctx, aistore.New(tx), f.wid, a.ID, f.now())
			if e != nil {
				return e
			}
			if got != (n == 0) {
				t.Fatalf("wrong durable permit on pass %d: %v", n, got)
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	var count int
	if e = f.db.QueryRow(`SELECT count(*) FROM ai_submission_observations WHERE attempt_id=$1`, a.ID).Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
}
func TestSubmissionObservationsRetainUnknownAndRejectHistoryMutation(t *testing.T) {
	f, in := attemptFixture(t)
	a, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		if _, e := ai.BeginSubmissionTx(ctx, store, f.wid, a.ID, f.now()); e != nil {
			return e
		}
		return ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, State: "unknown", ObservedAt: f.now()})
	})
	if e != nil {
		t.Fatal(e)
	}
	for _, q := range []string{`UPDATE ai_submission_observations SET state='rejected'`, `DELETE FROM ai_submission_observations`, `TRUNCATE ai_submission_observations CASCADE`} {
		if _, e = f.db.Exec(q); e == nil {
			t.Fatal("submission history mutated")
		}
	}
	// A direct adapter misuse cannot regress an unknown to rejected/clear its hold.
	_, e = f.db.Exec(`INSERT INTO ai_submission_observations(id,workspace_id,attempt_id,sequence,state,external_id,request_id,observed_at) VALUES($1,$2,$3,3,'rejected','','',clock_timestamp())`, kernel.NewID(), f.wid, a.ID)
	if e == nil {
		t.Fatal("database accepted unknown regression")
	}
}

func TestTaskSummaryCountsOnlyProviderSubmissionAttempts(t *testing.T) {
	f, in := attemptFixture(t)
	ctx := context.Background()
	first, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	observe := func(attemptID, state, asyncState string) {
		t.Helper()
		if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			store := aistore.New(tx)
			permit, err := ai.BeginSubmissionTx(ctx, store, f.wid, attemptID, f.now())
			if err != nil || !permit {
				t.Fatalf("issue submission permit: %v %v", permit, err)
			}
			if asyncState != "" {
				now := f.now()
				metadata := ai.EvidenceMetadata{TransportState: "transport_failed", TransportCallID: kernel.NewID(),
					TransportTiming: ai.ProviderTransportTiming{From: now, Before: now, AsyncState: asyncState}}
				if asyncState == "terminal" {
					metadata.TransportState, metadata.HTTPStatus = "response_received", 422
				}
				_, err := ai.RecordEvidenceTx(ctx, store, ai.EvidenceInput{
					WorkspaceID: f.wid, AttemptID: attemptID, EventID: kernel.NewID(), Direction: ai.EvidenceResponse, ObservedAt: now,
					Metadata: metadata,
				})
				if err != nil {
					return err
				}
			}
			return ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attemptID, State: state, ObservedAt: f.now()})
		}); err != nil {
			t.Fatal(err)
		}
	}
	observe(first.ID, "rejected", "terminal")
	cutoff := jobTimingClock(t, f)
	in.Number++
	second, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	observe(second.ID, "unknown", "pending")
	in.Number++
	preSendFailure, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	observe(preSendFailure.ID, "unknown", "unproven")
	in.Number++
	localRejection, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	observe(localRejection.ID, "rejected", "")
	in.Number++
	permitOnly, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		permit, err := ai.BeginSubmissionTx(ctx, aistore.New(tx), f.wid, permitOnly.ID, f.now())
		if err != nil || !permit {
			t.Fatalf("issue unused submission permit: %v %v", permit, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	in.Number++
	if _, err := prepareAttempt(f, in); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		asOf           *time.Time
		attempts, open int64
	}{{&cutoff, 1, 0}, {nil, 2, 1}} {
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			counts, err := creationreadmodel.TaskQueries(tx).CountTaskOutcomes(ctx, f.wid, []creation.TaskCreationWindow{{From: f.now().Add(-time.Hour), Before: f.now().Add(time.Hour)}}, sample.asOf, nil, creation.TaskFilters{})
			if err != nil {
				return err
			}
			var decoded struct {
				ProviderAttempts struct{ Total, Failed, Succeeded, Unfinished int64 }
			}
			data, err := json.Marshal(counts)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(data, &decoded); err != nil {
				return err
			}
			got := decoded.ProviderAttempts
			if counts.Total != 1 || got.Total != sample.attempts || got.Failed != 1 || got.Succeeded != 0 || got.Unfinished != sample.open {
				t.Errorf("unexpected task and provider counts: %s", data)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var taskID string
	if err := f.db.QueryRowContext(ctx, "SELECT video_task_id::text FROM workflow_runs WHERE id=$1", in.RunID).Scan(&taskID); err != nil {
		t.Fatal(err)
	}
	readPosition := func() creation.TaskTimelinePosition {
		t.Helper()
		var position creation.TaskTimelinePosition
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			timeline, err := creationreadmodel.TaskTimeline(tx).ReadTaskTimeline(ctx, taskID, nil, 100, true)
			if err != nil {
				return err
			}
			for _, event := range timeline.Events {
				if event.Kind == "provider_attempt" && event.ID == second.ID {
					position = event.TaskTimelinePosition
					return nil
				}
			}
			t.Fatal("submission missing from timeline")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return position
	}
	position := readPosition()
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		return ai.ObserveSubmissionTx(ctx, aistore.New(tx), ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: second.ID, State: "unknown", ObservedAt: f.now()})
	}); err != nil {
		t.Fatal(err)
	}
	if later := readPosition(); later != position {
		t.Errorf("a later observation moved the attempt cursor from %+v to %+v", position, later)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		for _, visible := range []bool{false, true} {
			timeline, err := creationreadmodel.TaskTimeline(tx).ReadTaskTimeline(ctx, taskID, nil, 100, visible)
			if err != nil {
				return err
			}
			states := map[string]string{}
			for _, event := range timeline.Events {
				if event.Kind == "provider_attempt" {
					states[event.ID] = event.Status
				}
			}
			if visible {
				if len(states) != 2 || states[first.ID] != "rejected" || states[second.ID] != "unknown" {
					t.Fatalf("unexpected attempts: %v", states)
				}
			} else if len(states) != 0 {
				t.Fatalf("unpermitted attempts: %v", states)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
