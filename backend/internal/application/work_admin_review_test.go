package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestHumanWorkReviewRevokedSessionCannotCommitAfterWaiting(t *testing.T) {
	f, graph := workVersionGraphFixture(t)
	v, _ := publishFinalOutcome(t, f, graph, false)
	output := readWorkOutput(t, f, v.ID)
	operator := axesAdmin(t, f)
	assessments := NewWorkAssessments(f.transactions, f.service, axesConfig())
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	lock, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	var pid int
	if err := lock.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM work_versions WHERE id=$1 FOR UPDATE`, v.ID).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := assessments.SubmitAdminWorkDecision(ctx, operator, f.wid, v.ID, AdminWorkDecisionInput{
			File:           WorkReviewFile{FileID: output.File.FileID, FileVersionID: output.File.VersionID, SHA256: output.File.SHA256},
			OutputResultID: output.ResultID, ActionID: identity.NewID(), Stream: "manual_review",
			State: "passed", ReasonCode: "POLICY_CONFIRMED", ExpectedRevision: "0",
		})
		result <- err
	}()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		var waiting bool
		if err := f.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("review did not reach the version lock")
		case err := <-result:
			t.Fatal("review returned before waiting on the version lock", err)
		case <-tick.C:
		}
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE admin_sessions SET revoked_at=$1 WHERE user_id=$2 AND revoked_at IS NULL`, f.now(), operator.UserID); err != nil {
		t.Fatal(err)
	}
	if err := lock.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatal("revoked operator committed a waiting decision", err)
	}
	var count int
	if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM work_version_assessment_events WHERE work_version_id=$1 AND stream='manual_review'`, v.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("revoked review left %d events: %v", count, err)
	}
}

func TestHumanWorkReviewPinsOutputAndCannotAuthorizePlayback(t *testing.T) {
	f, _, admin, v, _ := marketingRepairFixture(t)
	output := readWorkOutput(t, f, v.ID)
	assessments := NewWorkAssessments(f.transactions, f.service, axesConfig())
	ctx := context.Background()
	if _, err := assessments.ReadAdminWorkReview(ctx, f.session, f.wid, v.ID); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatal("merchant reached operator review", err)
	}
	view, err := assessments.ReadAdminWorkReview(ctx, admin, f.wid, v.ID)
	if err != nil || view.Review.File == nil || view.OutputResultID != output.ResultID ||
		view.Review.File.FileVersionID != output.File.VersionID || view.Review.File.SHA256 != output.File.SHA256 {
		t.Fatalf("operator received the wrong source: %+v, %v", view, err)
	}
	inspection, err := assessments.ReadAdminInspections(ctx, admin, f.wid, v.ID)
	if err != nil || inspection.Status != "ready" || inspection.ProfileDigest != "" || inspection.OutputResultID != output.ResultID {
		t.Fatal("review fixture is not a published legacy output", inspection, err)
	}
	in := AdminWorkDecisionInput{File: *view.Review.File, OutputResultID: output.ResultID, ActionID: identity.NewID(),
		Stream: "manual_review", State: "passed", ReasonCode: "POLICY_CONFIRMED", ExpectedRevision: view.ManualRevision}
	bad := in
	bad.OutputResultID = identity.NewID()
	if _, err := assessments.SubmitAdminWorkDecision(ctx, admin, f.wid, v.ID, bad); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("operator used another evidence result", err)
	}
	bad = in
	bad.Stream = "machine_review"
	if _, err := assessments.SubmitAdminWorkDecision(ctx, admin, f.wid, v.ID, bad); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("manual endpoint accepted a machine decision", err)
	}
	recorded, err := assessments.SubmitAdminWorkDecision(ctx, admin, f.wid, v.ID, in)
	if err != nil || recorded.Revision != "1" || recorded.State != "passed" {
		t.Fatalf("manual decision not persisted: %+v, %v", recorded, err)
	}
	if replay, err := assessments.SubmitAdminWorkDecision(ctx, admin, f.wid, v.ID, in); err != nil || replay != recorded {
		t.Fatalf("manual decision replay changed: %+v, %v", replay, err)
	}
	quality := in
	quality.ActionID = identity.NewID()
	quality.Stream, quality.State, quality.ReasonCode, quality.ExpectedRevision = "quality", "defect", "PRODUCT_MISMATCH", view.QualityRevision
	if decision, err := assessments.SubmitAdminWorkDecision(ctx, admin, f.wid, v.ID, quality); err != nil || decision.State != "defect" || decision.Revision != "2" {
		t.Fatalf("quality decision not persisted: %+v, %v", decision, err)
	}
	merchant, err := f.service.ReadWorkReviewVersion(ctx, f.session, f.wid, f.project, v.ID)
	if err != nil || merchant.ManualReview != "passed" || merchant.MachineReview != "unknown" || merchant.Quality != "defect" ||
		merchant.Technical != "succeeded" || merchant.Acceptance != "unaccepted" || merchant.PlaybackRequestable || merchant.DeliveryRequestable {
		t.Fatalf("manual decision replaced the machine gate: %+v, %v", merchant, err)
	}
}
