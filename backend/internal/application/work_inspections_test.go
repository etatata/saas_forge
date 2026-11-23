package application

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
)

func TestAdminQualityCannotTreatUnverifiableSourceAsLegacy(t *testing.T) {
	f, version, output, assessments := axesFixture(t)
	ctx := context.Background()
	admin := axesAdmin(t, f)
	view, err := f.service.ReadWorkInspections(ctx, f.session, f.wid, f.project, version.ID)
	if err != nil || view.Status != "pending_output" || view.PlaybackRequestable {
		t.Fatal(view, err)
	}
	decision := AdminWorkDecisionInput{
		File:           WorkReviewFile{FileID: output.File.FileID, FileVersionID: output.File.VersionID, SHA256: output.File.SHA256},
		OutputResultID: output.ResultID, Stream: media.QualityStream, State: "passed", ReasonCode: "CONFIRMED_FACTS_MATCH",
		ExpectedRevision: "0", ActionID: kernel.NewID(),
	}
	if _, err := assessments.SubmitAdminWorkDecision(ctx, admin, f.wid, version.ID, decision); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("unverified source allowed a new quality decision", err)
	}
}

func TestWorkInspectionEvidenceAndQualityAreVersionScoped(t *testing.T) {
	f, version, output, assessments := axesFixture(t)
	ctx := context.Background()
	actor := media.AssessmentActor{Domain: "admin", ID: axesAdmin(t, f).UserID}
	source := media.InspectionSource{
		WorkVersionID: version.ID, ResultID: output.ResultID, FileID: output.File.FileID,
		FileVersionID: output.File.VersionID, FileSHA256: output.File.SHA256, SpecDigest: version.SpecDigest,
		ProfileDigest: strings.Repeat("a", 64), PolicyRef: "test-inspection-v1", DurationMS: 30000,
	}
	checks := media.InspectionChecks{Product: "passed", Captions: "passed", Sync: "passed", Composition: "passed", Sound: "passed", Style: "passed"}
	appendInspection := func(action string, src media.InspectionSource, end int64, results media.InspectionChecks, rollback error) (record media.InspectionEvidence, err error) {
		err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			var err error
			record, err = media.AppendWorkInspectionTx(ctx, mediastore.New(tx), f.wid, actor, action, src, 0, end, results)
			if err != nil {
				return err
			}
			return rollback
		})
		return record, err
	}
	quality := func(src media.InspectionSource, report media.InspectionEvidence, in media.AssessmentInput, rollback error) (event media.AssessmentEvent, err error) {
		err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			var err error
			event, err = media.RecordInspectedQualityTx(ctx, mediastore.New(tx), f.wid, actor, in, src, report.ID, report.Digest)
			if err != nil {
				return err
			}
			return rollback
		})
		return event, err
	}
	action := kernel.NewID()
	type receipt struct {
		record media.InspectionEvidence
		err    error
	}
	results := make(chan receipt, 2)
	for range 2 {
		go func() {
			record, err := appendInspection(action, source, 20000, checks, nil)
			results <- receipt{record, err}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.record.ID == "" || first.record != second.record {
		t.Fatal("concurrent replay did not keep one report", first.err, second.err)
	}
	if _, err := appendInspection(action, source, 21000, checks, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("same action accepted changed coverage", err)
	}
	pass := axesInput(version, output, media.QualityStream, "passed", "CONFIRMED_FACTS_MATCH", 0)
	if _, err := quality(source, first.record, pass, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("prefix passed as full film", err)
	}
	rolledBack := errors.New("test rollback")
	if _, err := appendInspection(kernel.NewID(), source, 30000, checks, rolledBack); !errors.Is(err, rolledBack) {
		t.Fatal(err)
	}
	checks.Sound = "defect"
	defect, err := appendInspection(kernel.NewID(), source, 30000, checks, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := quality(source, defect, pass, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("sound defect accepted as quality pass", err)
	}
	productDefect := axesInput(version, output, media.QualityStream, "defect", "PRODUCT_MISMATCH", 0)
	if _, err := quality(source, defect, productDefect, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("sound defect accepted as a product fact", err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := mediastore.New(tx)
		proof := media.AssessmentEvidence{WorkVersionID: version.ID, FileID: source.FileID, FileVersionID: source.FileVersionID,
			FileSHA256: source.FileSHA256, SpecDigest: source.SpecDigest, Stream: productDefect.Stream, State: productDefect.State,
			EvidenceID: source.ResultID, EvidenceDigest: defect.Digest, PolicyRef: source.PolicyRef, OccurredAt: defect.RecordedAt}
		event, err := media.RecordAssessmentTx(ctx, store, f.wid, actor, productDefect, proof)
		if err != nil {
			return err
		}
		return store.LinkWorkInspectionAssessment(ctx, f.wid, event.ID, defect.ID)
	}); err == nil || !strings.Contains(err.Error(), "MEDIA_INSPECTION_ASSESSMENT_INVALID") {
		t.Fatal("SQL associated a product defect with sound evidence", err)
	}
	audioDefect := axesInput(version, output, media.QualityStream, "defect", "AUDIO_VIDEO_MISMATCH", 0)
	if _, err := quality(source, defect, audioDefect, rolledBack); !errors.Is(err, rolledBack) {
		t.Fatal("sound evidence failed to support an audio defect", err)
	}
	checks.Sound = "passed"
	full, err := appendInspection(kernel.NewID(), source, 30000, checks, nil)
	if err != nil {
		t.Fatal(err)
	}
	drifted := source
	drifted.ProfileDigest = strings.Repeat("b", 64)
	if _, err := quality(drifted, full, pass, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("changed profile accepted an old report", err)
	}
	drifted = source
	drifted.FileVersionID = kernel.NewID()
	if _, err := appendInspection(kernel.NewID(), drifted, 30000, checks, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("different file accepted original output", err)
	}
	wrongDigest := full
	wrongDigest.Digest = strings.Repeat("c", 64)
	if _, err := quality(source, wrongDigest, pass, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("wrong digest accepted", err)
	}
	wrongEvidence := pass
	wrongEvidence.EvidenceID = full.ID
	if _, err := quality(source, full, wrongEvidence, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("inspection replaced original output result", err)
	}
	if _, err := quality(source, full, pass, rolledBack); !errors.Is(err, rolledBack) {
		t.Fatal(err)
	}
	event, err := quality(source, full, pass, nil)
	if err != nil || event.Input.EvidenceID != output.ResultID || event.Revision != 1 {
		t.Fatal("expected one linked original quality decision", event.Revision, err)
	}
	replay, err := quality(source, full, pass, nil)
	if err != nil || replay.ID != event.ID {
		t.Fatal("quality replay created a new decision", err)
	}
	var reports, events int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM work_version_inspections),(SELECT count(*) FROM work_version_assessment_events WHERE stream='quality')`).Scan(&reports, &events); err != nil || reports != 3 || events != 1 {
		t.Fatal("replay or rollback changed persisted history", reports, events, err)
	}
	var inspectionID string
	if err := f.db.QueryRow(`SELECT inspection_id FROM work_version_inspection_assessments WHERE workspace_id=$1 AND assessment_id=$2`, f.wid, event.ID).Scan(&inspectionID); err != nil || inspectionID != full.ID {
		t.Fatal("quality decision lost its report association", err)
	}
	if _, err := f.db.Exec(`DELETE FROM work_version_inspections WHERE id=$1`, defect.ID); err == nil || !strings.Contains(err.Error(), "MEDIA_IDENTITY_IMMUTABLE") {
		t.Fatal("historical defect could be deleted", err)
	}
	if _, err := f.db.Exec(`INSERT INTO work_version_inspection_assessments(workspace_id,assessment_id,inspection_id) VALUES($1,$2,$3)`, f.wid, event.ID, first.record.ID); err == nil || !strings.Contains(err.Error(), "MEDIA_INSPECTION_ASSESSMENT_INVALID") {
		t.Fatal("SQL accepted a different report for a quality decision", err)
	}

	graph := newWorkGraphForTask(t, f, version.TaskID, "inspection-v2-intent")
	next, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(graph))
	if err != nil {
		t.Fatal(err)
	}
	_, nextOutput, err := publishWorkOutput(ctx, f, claimCompose(t, f), kernel.NewID(), next.ID, media.FileReference{FileID: output.File.FileID, VersionID: output.File.VersionID})
	if err != nil {
		t.Fatal(err)
	}
	nextSource := source
	nextSource.WorkVersionID, nextSource.ResultID, nextSource.SpecDigest = next.ID, nextOutput.ResultID, next.SpecDigest
	nextPass := axesInput(next, nextOutput, media.QualityStream, "passed", "CONFIRMED_FACTS_MATCH", 0)
	if _, err := quality(nextSource, full, nextPass, nil); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("new version inherited a report for the same bytes", err)
	}
	if axes, err := assessments.ReadMerchantAxes(ctx, f.session, f.wid, f.project, next.ID); err != nil || axes.Quality.State != "unreviewed" {
		t.Fatal("new version inherited quality state", err)
	}
}
