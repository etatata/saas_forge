package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestWorkAxesEventHeadOutboxFailuresRollbackEveryFact(t *testing.T) {
	for _, point := range []struct {
		table  string
		commit bool
	}{{"work_version_assessment_events", false}, {"work_version_axis_heads", false}, {"work_version_assessment_outbox", false}, {"work_version_assessment_outbox", true}} {
		t.Run(fmt.Sprintf("%s_commit_%t", point.table, point.commit), func(t *testing.T) {
			f, v, o, a := axesFixture(t)
			before := axesSnapshot(t, f)
			rejectWorkWrite(t, f, point.table, point.commit)
			out, err := a.RecordMachineReview(context.Background(), f.wid, axesInput(v, o, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0))
			requireWorkWriteError(t, err)
			if out.ID != "" || !reflect.DeepEqual(before, axesSnapshot(t, f)) {
				t.Fatal("write failure retained assessment or returned success")
			}
		})
	}
}
func TestWorkAxesConcurrentDuplicateAndCompareAndSwap(t *testing.T) {
	for _, same := range []bool{true, false} {
		t.Run(fmt.Sprintf("same_action_%t", same), func(t *testing.T) {
			f, v, o, a := axesFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			first := axesInput(v, o, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0)
			second := first
			if !same {
				second.ActionID = identity.NewID()
				second.State = "rejected"
				second.ReasonCode = "POLICY_REJECTED"
			}
			release, wait := pauseVariantInsert(t, f, "work_version_assessment_events", "true")
			type result struct {
				e   media.AssessmentEvent
				err error
			}
			done := make(chan result, 2)
			go func() { e, err := a.RecordMachineReview(ctx, f.wid, first); done <- result{e, err} }()
			wait(ctx, 1)
			go func() { e, err := a.RecordMachineReview(ctx, f.wid, second); done <- result{e, err} }()
			wait(ctx, 2)
			release()
			r1, r2 := <-done, <-done
			if same {
				if r1.err != nil || r2.err != nil || !reflect.DeepEqual(r1.e, r2.e) {
					t.Fatal("concurrent duplicate split receipt", r1.err, r2.err)
				}
			} else {
				if (r1.err == nil) == (r2.err == nil) || !(errors.Is(r1.err, identity.ErrConflict) || errors.Is(r2.err, identity.ErrConflict)) {
					t.Fatal("both conflicting callbacks advanced revision", r1.err, r2.err)
				}
			}
			var events, heads, outbox int
			if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM work_version_assessment_events),(SELECT count(*) FROM work_version_axis_heads),(SELECT count(*) FROM work_version_assessment_outbox)`).Scan(&events, &heads, &outbox); err != nil {
				t.Fatal(err)
			}
			if events != 1 || heads != 1 || outbox != 1 {
				t.Fatal("duplicate or conflict wrote partial facts", events, heads, outbox)
			}
		})
	}
}
func TestWorkAxesSQLRejectsRetargetingMutationIncompleteEventAndHeadDrift(t *testing.T) {
	f, v, o, a := axesFixture(t)
	ctx := context.Background()
	in := axesInput(v, o, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0)
	if _, err := a.RecordMachineReview(ctx, f.wid, in); err != nil {
		t.Fatal(err)
	}
	before := axesSnapshot(t, f)
	for _, query := range []string{
		`UPDATE work_version_assessment_events SET state='rejected'`,
		`DELETE FROM work_version_assessment_events`,
		`UPDATE work_version_assessment_outbox SET kind='axis_changed'`,
		`DELETE FROM work_version_axis_heads`,
		`UPDATE work_version_axis_heads SET revision=revision+2`,
		`TRUNCATE work_version_assessment_events,work_version_axis_heads,work_version_assessment_outbox`,
	} {
		t.Run(query, func(t *testing.T) {
			err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error { _, err := tx.ExecContext(ctx, query); return err })
			if err == nil {
				t.Fatal("assessment history was mutable")
			}
			if !reflect.DeepEqual(before, axesSnapshot(t, f)) {
				t.Fatal("rejected mutation retained changes")
			}
		})
	}
	// Direct SQL cannot commit a valid event without advancing its head/outbox.
	err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		target, err := assessmentTarget(ctx, tx, f.wid, in)
		if err != nil {
			return err
		}
		in.ActionID = identity.NewID()
		in.ExpectedRevision = 1
		p, err := a.config.VerifyMachineReview(ctx, tx, target, in)
		if err != nil {
			return err
		}
		at, err := mediastore.New(tx).DBNow(ctx)
		if err != nil {
			return err
		}
		return mediastore.New(tx).InsertAssessmentEvent(ctx, media.AssessmentEvent{ID: identity.NewID(), WorkspaceID: f.wid, Input: in, Actor: media.AssessmentActor{Domain: "system", ProducerRef: a.config.ProducerRef}, Evidence: p, Revision: 2, ReasonClass: "policy", RecordedAt: at})
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Message != "MEDIA_ASSESSMENT_INCOMPLETE" || !reflect.DeepEqual(before, axesSnapshot(t, f)) {
		t.Fatal("incomplete SQL event committed", err)
	}
}
func TestWorkAxesAcceptanceRejectsOtherProjectAndHumanEvidenceDrift(t *testing.T) {
	f, v, o, a := axesFixture(t)
	ctx := context.Background()
	in := axesInput(v, o, media.AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE", 0)
	for _, kind := range []string{"project", "file_version", "hash", "evidence", "reason"} {
		t.Run(kind, func(t *testing.T) {
			input := in
			project := f.project
			switch kind {
			case "project":
				project = identity.NewID()
			case "file_version":
				input.FileVersionID = identity.NewID()
			case "hash":
				input.FileSHA256 = "invalid"
			case "evidence":
				input.EvidenceID = identity.NewID()
			case "reason":
				input.ReasonCode = "arbitrary user text"
			}
			before := axesSnapshot(t, f)
			out, err := a.RecordAcceptance(ctx, f.session, f.wid, project, input)
			if err == nil || out.ID != "" || !reflect.DeepEqual(before, axesSnapshot(t, f)) {
				t.Fatal("unbound human decision changed facts", kind, err)
			}
		})
	}
}

func TestWorkAxesSQLBindsActorFileAndWorkspace(t *testing.T) {
	f, v, o, a := axesFixture(t)
	ctx := context.Background()
	e, err := a.RecordMachineReview(ctx, f.wid, axesInput(v, o, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0))
	if err != nil {
		t.Fatal(err)
	}
	before := axesSnapshot(t, f)
	for _, kind := range []string{"file", "workspace", "actor"} {
		t.Run(kind, func(t *testing.T) {
			err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
				cloned := e
				cloned.ID = identity.NewID()
				cloned.Input.ActionID = identity.NewID()
				cloned.Input.ExpectedRevision = 1
				cloned.Revision = 2
				switch kind {
				case "file":
					cloned.Input.FileVersionID = identity.NewID()
				case "workspace":
					cloned.WorkspaceID = identity.NewID()
				case "actor":
					cloned.Actor = media.AssessmentActor{Domain: "merchant", ID: f.session.UserID}
				}
				return mediastore.New(tx).InsertAssessmentEvent(ctx, cloned)
			})
			var pg *pgconn.PgError
			if !errors.As(err, &pg) || (pg.Code != "23503" && pg.Code != "23514" && !(pg.Code == "P0001" && pg.Message == "MEDIA_ASSESSMENT_SOURCE_INVALID")) || !reflect.DeepEqual(before, axesSnapshot(t, f)) {
				t.Fatal("SQL accepted mismatched axis source", kind, err)
			}
		})
	}
}
