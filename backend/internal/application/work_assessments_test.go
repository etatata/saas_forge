package application

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"github.com/pquerna/otp/totp"
)

func axesAdmin(t *testing.T, f admissionFixture) identity.Session {
	t.Helper()
	return provisionTestAdmin(t, f, "axis-reviewer@example.test", "content_review")
}

func provisionTestAdmin(t *testing.T, f admissionFixture, email string, permissions ...string) identity.Session {
	t.Helper()
	const password = "synthetic-axis-admin-password"
	auth, err := identity.New(identityinfra.Configure(f.db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("I", 32)), OperatorRef: "test:axis-operator", MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", Now: f.now}))
	if err != nil {
		t.Fatal(err)
	}
	e, err := auth.ProvisionAdmin(context.Background(), email, password, permissions)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE admin_users SET email_verified_at=$1 WHERE id=$2`, f.now(), e.UserID); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(e.URI)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(u.Query().Get("secret"), f.now())
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := auth.Login(context.Background(), identity.Admin, email, password, code, "axis-test")
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func axesConfig() WorkAssessmentConfig {
	verify := func(ctx context.Context, tx *sql.Tx, v media.WorkVersionView, in media.AssessmentInput) (media.AssessmentEvidence, error) {
		at, err := mediastore.New(tx).DBNow(ctx)
		return media.AssessmentEvidence{WorkVersionID: v.Version.ID, FileID: in.FileID, FileVersionID: in.FileVersionID, FileSHA256: in.FileSHA256, SpecDigest: v.Version.SpecDigest, Stream: in.Stream, State: in.State, EvidenceID: in.EvidenceID, EvidenceDigest: strings.Repeat("d", 64), PolicyRef: "synthetic-policy-v1", ExpectedRevision: in.ExpectedRevision, OccurredAt: at}, err
	}
	return WorkAssessmentConfig{ProducerRef: "synthetic-verifier", ManualPolicyRef: "synthetic-manual-v1", QualityPolicyRef: "synthetic-quality-v1", AcceptancePolicyRef: "synthetic-acceptance-v1", VerifyMachineReview: verify, VerifyTechnical: verify}
}
func axesInput(v media.WorkVersion, o media.WorkOutput, stream, state, reason string, revision int64) media.AssessmentInput {
	return media.AssessmentInput{ActionID: identity.NewID(), WorkVersionID: v.ID, FileID: o.File.FileID, FileVersionID: o.File.VersionID, FileSHA256: o.File.SHA256, Stream: stream, State: state, ReasonCode: reason, EvidenceID: o.ResultID, ExpectedRevision: revision}
}
func axesFixture(t *testing.T) (admissionFixture, media.WorkVersion, media.WorkOutput, *WorkAssessments) {
	t.Helper()
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	_, o, err := publishWorkOutput(ctx, f, claimCompose(t, f), identity.NewID(), v.ID, media.FileReference{FileID: file, VersionID: version})
	if err != nil {
		t.Fatal(err)
	}
	return f, v, o, NewWorkAssessments(f.transactions, f.service, axesConfig())
}
func axesSnapshot(t *testing.T, f admissionFixture) map[string]string {
	t.Helper()
	out := workStateSnapshot(t, f)
	for _, table := range []string{"work_version_assessment_events", "work_version_axis_heads", "work_version_assessment_outbox"} {
		var raw string
		if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text),'[]')::text FROM ` + table + ` x`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out[table] = raw
	}
	return out
}

func TestMerchantWorkActionsAreBoundToExactFileAndIndependent(t *testing.T) {
	f, version, output, _ := axesFixture(t)
	ctx := context.Background()
	file := WorkReviewFile{FileID: output.File.FileID, FileVersionID: output.File.VersionID, SHA256: output.File.SHA256}
	before := workStateSnapshot(t, f)
	accept := WorkAcceptanceInput{ActionID: identity.NewID(), ExpectedRevision: "0", WorkReviewFile: file}
	wrong := accept
	wrong.SHA256 = strings.Repeat("f", 64)
	if _, err := f.service.AcceptWorkVersion(ctx, f.session, f.wid, f.project, version.ID, wrong); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("wrong file digest accepted", err)
	}
	a, err := f.service.AcceptWorkVersion(ctx, f.session, f.wid, f.project, version.ID, accept)
	if err != nil || a.Revision != "1" || a.State != "accepted" {
		t.Fatal("explicit acceptance did not persist", a, err)
	}
	if replay, err := f.service.AcceptWorkVersion(ctx, f.session, f.wid, f.project, version.ID, accept); err != nil || replay != a {
		t.Fatal("acceptance replay changed its receipt", replay, err)
	}
	accept.ActionID = identity.NewID()
	if _, err := f.service.AcceptWorkVersion(ctx, f.session, f.wid, f.project, version.ID, accept); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale acceptance revision accepted", err)
	}
	in := WorkAppealInput{ActionID: identity.NewID(), ReasonCode: "PRICE_MISMATCH", WorkReviewFile: file}
	old := in
	old.FileVersionID = identity.NewID()
	if _, err := f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, version.ID, old); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("appeal used a different file version", err)
	}
	appeal, err := f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, version.ID, in)
	if err != nil || appeal.ID == "" || appeal.Status != "submitted" || appeal.ReasonCode != in.ReasonCode {
		t.Fatal("objective appeal did not persist", appeal, err)
	}
	if replay, err := f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, version.ID, in); err != nil || replay != appeal {
		t.Fatal("appeal replay changed its receipt", replay, err)
	}
	in.ReasonCode = "BRAND_MISMATCH"
	if _, err := f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, version.ID, in); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("appeal key reused for a different reason", err)
	}
	in.ActionID, in.ReasonCode = identity.NewID(), "CREATIVE_CHANGE_REQUESTED"
	if _, err := f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, version.ID, in); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("new creative scope accepted as an objective appeal", err)
	}
	view, err := f.service.ReadWorkReviewVersion(ctx, f.session, f.wid, f.project, version.ID)
	if err != nil || view.Acceptance != "accepted" || view.AcceptanceRevision != "1" ||
		view.Technical != "pending" || view.MachineReview != "unknown" || view.Quality != "unreviewed" ||
		view.DeliveryRequestable || view.LatestAppeal == nil || *view.LatestAppeal != appeal {
		t.Fatal("merchant actions changed unrelated axes or lost the original appeal", view, err)
	}
	if got := workStateSnapshot(t, f); !reflect.DeepEqual(before, got) {
		t.Fatal("merchant review actions changed underlying work, task, or accounting", got)
	}

	graph := newWorkGraphForTask(t, f, version.TaskID, "merchant-review-v2")
	next, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(graph))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = publishWorkOutput(ctx, f, claimCompose(t, f), identity.NewID(), next.ID,
		media.FileReference{FileID: file.FileID, VersionID: file.FileVersionID}); err != nil {
		t.Fatal(err)
	}
	nextReview, err := f.service.ReadWorkReviewVersion(ctx, f.session, f.wid, f.project, next.ID)
	if err != nil || nextReview.LatestAppeal != nil || nextReview.Acceptance != "unaccepted" || nextReview.AcceptanceRevision != "0" {
		t.Fatal("a second work version with the same bytes inherited either action", nextReview, err)
	}
	old = WorkAppealInput{ActionID: old.ActionID, ReasonCode: "PRICE_MISMATCH", WorkReviewFile: file}
	if _, err = f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, next.ID, old); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("the same appeal key retargeted the other version", err)
	}
	if _, err = f.db.Exec(`UPDATE merchant_sessions SET revoked_at=$1 WHERE user_id=$2`, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if got, err := f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, version.ID, old); !errors.Is(err, identity.ErrUnauthenticated) || got.ID != "" {
		t.Fatal("revoked session retrieved an old appeal receipt", got, err)
	}
}

func TestWorkAxesIndependentFactsReviewUnavailableAndExplicitAcceptance(t *testing.T) {
	f, v, o, a := axesFixture(t)
	ctx := context.Background()
	admin := axesAdmin(t, f)
	initial, err := a.ReadMerchantAxes(ctx, f.session, f.wid, f.project, v.ID)
	if err != nil || initial.Technical.State != "pending" || initial.Review.Machine.State != "unknown" || initial.Acceptance.State != "unaccepted" {
		t.Fatal("bound playable metadata invented an assessment", err)
	}
	if _, err := a.RecordMachineReview(ctx, f.wid, axesInput(v, o, media.MachineReviewStream, "unavailable", "SERVICE_UNAVAILABLE", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordAdminDecision(ctx, admin, f.wid, axesInput(v, o, media.ManualReviewStream, "passed", "POLICY_CONFIRMED", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordAdminDecision(ctx, admin, f.wid, axesInput(v, o, media.QualityStream, "passed", "CONFIRMED_FACTS_MATCH", 0)); err != nil {
		t.Fatal(err)
	}
	accept := axesInput(v, o, media.AcceptanceStream, "needs_repair", "PRICE_MISMATCH", 0)
	first, err := a.RecordAcceptance(ctx, f.session, f.wid, f.project, accept)
	if err != nil {
		t.Fatal(err)
	}
	snap := axesSnapshot(t, f)
	again, err := a.RecordAcceptance(ctx, f.session, f.wid, f.project, accept)
	if err != nil || !reflect.DeepEqual(first, again) || !reflect.DeepEqual(snap, axesSnapshot(t, f)) {
		t.Fatal("replay changed facts", err)
	}
	current, err := a.ReadAdminAxes(ctx, admin, f.wid, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	gate := media.EvaluateVersionAxes(current)
	if gate.Technical || gate.Review || !gate.Quality || gate.Accepted || current.Acceptance.ReasonClass != "objective" {
		t.Fatal("independent facts collapsed", gate)
	}
	if _, err := a.RecordAcceptance(ctx, f.session, f.wid, f.project, axesInput(v, o, media.AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordMachineReview(ctx, f.wid, axesInput(v, o, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 1)); err != nil {
		t.Fatal(err)
	}
	// An old callback with a new action cannot overwrite revision 2.
	snap = axesSnapshot(t, f)
	_, err = a.RecordMachineReview(ctx, f.wid, axesInput(v, o, media.MachineReviewStream, "rejected", "POLICY_REJECTED", 0))
	if !errors.Is(err, identity.ErrConflict) || !reflect.DeepEqual(snap, axesSnapshot(t, f)) {
		t.Fatal("stale callback overwrote newer decision", err)
	}
	// An old exact receipt remains immutable, without moving the current head.
	again, err = a.RecordAcceptance(ctx, f.session, f.wid, f.project, accept)
	if err != nil || again.ID != first.ID || !reflect.DeepEqual(snap, axesSnapshot(t, f)) {
		t.Fatal("old receipt reset current acceptance", err)
	}
}

func TestMachineReviewRecoveryReplaysPersistentActionAfterWorkerRestart(t *testing.T) {
	f, v, o, assessments := axesFixture(t)
	ctx := context.Background()
	in := axesInput(v, o, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0)
	first, err := assessments.RecordMachineReview(ctx, f.wid, in)
	if err != nil {
		t.Fatal("initial machine review", err)
	}

	// A new application instance represents a worker restart. The action key
	// and exact file identity are the only recovery inputs.
	restarted := NewWorkAssessments(f.transactions, f.service, axesConfig())
	replay, err := restarted.RecoverMachineReview(ctx, f.wid, in)
	if err != nil || replay.ID != first.ID || replay.Revision != first.Revision {
		t.Fatalf("persistent machine review recovery changed receipt: got=%+v want=%+v err=%v", replay, first, err)
	}
	var events, heads, outbox int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM work_version_assessment_events WHERE workspace_id=$1 AND work_version_id=$2 AND stream='machine_review'),(SELECT count(*) FROM work_version_axis_heads WHERE workspace_id=$1 AND work_version_id=$2 AND stream='machine_review'),(SELECT count(*) FROM work_version_assessment_outbox WHERE workspace_id=$1 AND work_version_id=$2 AND stream='machine_review')`, f.wid, v.ID).Scan(&events, &heads, &outbox); err != nil {
		t.Fatal("read machine review facts", err)
	}
	if events != 1 || heads != 1 || outbox != 1 {
		t.Fatalf("recovery duplicated machine review facts: events=%d heads=%d outbox=%d", events, heads, outbox)
	}
}
func TestWorkAxesVersionTwoNeverInheritsVersionOneEvenWithSameFile(t *testing.T) {
	f, v, o, a := axesFixture(t)
	ctx := context.Background()
	admin := axesAdmin(t, f)
	if _, err := a.RecordMachineReview(ctx, f.wid, axesInput(v, o, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordAdminDecision(ctx, admin, f.wid, axesInput(v, o, media.QualityStream, "passed", "CONFIRMED_FACTS_MATCH", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordAcceptance(ctx, f.session, f.wid, f.project, axesInput(v, o, media.AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE", 0)); err != nil {
		t.Fatal(err)
	}
	g := newWorkGraphForTask(t, f, v.TaskID, "axes-v2-intent")
	next, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := publishWorkOutput(ctx, f, claimCompose(t, f), identity.NewID(), next.ID, media.FileReference{FileID: o.File.FileID, VersionID: o.File.VersionID}); err != nil {
		t.Fatal(err)
	}
	current, err := a.ReadMerchantAxes(ctx, f.session, f.wid, f.project, next.ID)
	if err != nil || current.Output == nil || current.Review.Machine.State != "unknown" || current.Quality.State != "unreviewed" || current.Acceptance.State != "unaccepted" || current.Technical.State != "pending" {
		t.Fatal("V2 inherited V1 facts", err)
	}
	old, err := a.ReadMerchantAxes(ctx, f.session, f.wid, f.project, v.ID)
	if err != nil || old.Acceptance.State != "accepted" || old.Review.Machine.State != "passed" {
		t.Fatal("V2 changed V1", err)
	}
}
func TestWorkAxesAuthorizationIsCurrentSeparateAndNeverPlatformAcceptance(t *testing.T) {
	f, v, o, a := axesFixture(t)
	ctx := context.Background()
	admin := axesAdmin(t, f)
	in := axesInput(v, o, media.ManualReviewStream, "passed", "POLICY_CONFIRMED", 0)
	if _, err := a.RecordAdminDecision(ctx, f.session, f.wid, in); !errors.Is(err, identity.ErrForbidden) {
		t.Fatal("merchant reviewed content", err)
	}
	if _, err := a.RecordAcceptance(ctx, admin, f.wid, f.project, axesInput(v, o, media.AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE", 0)); !errors.Is(err, identity.ErrForbidden) {
		t.Fatal("admin accepted for merchant", err)
	}
	if _, err := a.RecordAdminDecision(ctx, admin, f.wid, in); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE admin_users SET permissions='["content.configure"]' WHERE id=$1`, admin.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordAdminDecision(ctx, admin, f.wid, in); !errors.Is(err, identity.ErrForbidden) {
		t.Fatal("revoked permission replayed decision", err)
	}
	if _, err := a.ReadAdminAxes(ctx, admin, f.wid, v.ID); !errors.Is(err, identity.ErrForbidden) {
		t.Fatal("configure permission exposed review", err)
	}
	accept := axesInput(v, o, media.AcceptanceStream, "declined", "SUBJECTIVE_PREFERENCE", 0)
	if _, err := a.RecordAcceptance(ctx, f.session, f.wid, f.project, accept); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE merchant_sessions SET revoked_at=$1 WHERE user_id=$2`, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	out, err := a.RecordAcceptance(ctx, f.session, f.wid, f.project, accept)
	if !errors.Is(err, identity.ErrUnauthenticated) || out.ID != "" {
		t.Fatal("revoked session retrieved decision receipt", err)
	}
	read, err := a.ReadMerchantAxes(ctx, f.session, f.wid, f.project, v.ID)
	if !errors.Is(err, identity.ErrUnauthenticated) || read.Version.ID != "" {
		t.Fatal("revoked session read four axes", err)
	}
}
func TestWorkAxesServerEvidenceFailsClosedAndRejectsWrongTarget(t *testing.T) {
	f, v, o, a := axesFixture(t)
	ctx := context.Background()
	in := axesInput(v, o, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0)
	off := NewWorkAssessments(f.transactions, f.service, WorkAssessmentConfig{})
	if _, err := off.RecordMachineReview(ctx, f.wid, in); !errors.Is(err, media.ErrUnavailable) {
		t.Fatal("missing verifier accepted claim", err)
	}
	original := a.config.VerifyMachineReview
	for _, kind := range []string{"file", "spec", "state", "revision", "future"} {
		t.Run(kind, func(t *testing.T) {
			a.config.VerifyMachineReview = func(ctx context.Context, tx *sql.Tx, target media.WorkVersionView, input media.AssessmentInput) (media.AssessmentEvidence, error) {
				p, err := original(ctx, tx, target, input)
				switch kind {
				case "file":
					p.FileVersionID = identity.NewID()
				case "spec":
					p.SpecDigest = strings.Repeat("e", 64)
				case "state":
					p.State = "rejected"
				case "revision":
					p.ExpectedRevision++
				case "future":
					p.OccurredAt = p.OccurredAt.Add(time.Hour)
				}
				return p, err
			}
			snap := axesSnapshot(t, f)
			out, err := a.RecordMachineReview(ctx, f.wid, in)
			if err == nil || out.ID != "" || !reflect.DeepEqual(snap, axesSnapshot(t, f)) {
				t.Fatal("unbound server evidence changed facts", err)
			}
		})
	}
}
func TestWorkAxesTechnicalRequiresLiveCompositionResultAndCheckpoint(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	ref := media.FileReference{FileID: file, VersionID: version}
	j := claimCompose(t, f)
	cfg := axesConfig()
	base := cfg.VerifyTechnical
	resultID := identity.NewID()
	cfg.VerifyTechnical = func(ctx context.Context, tx *sql.Tx, target media.WorkVersionView, in media.AssessmentInput) (media.AssessmentEvidence, error) {
		p, err := base(ctx, tx, target, in)
		p.TechnicalResultID = resultID
		return p, err
	}
	a := NewWorkAssessments(f.transactions, f.service, cfg)
	var saved workflow.JobResult
	err = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		var err error
		saved, err = workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: resultID, Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			if err := workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), r, strings.Repeat("c", 64)); err != nil {
				return err
			}
			o, err := BindComposedOutputTx(ctx, tx, r, v.ID, ref)
			if err != nil {
				return err
			}
			_, err = a.RecordTechnicalTx(ctx, tx, r, axesInput(v, o, media.TechnicalStream, "succeeded", "SPEC_CONFIRMED", 0))
			return err
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	current, err := a.ReadMerchantAxes(ctx, f.session, f.wid, f.project, v.ID)
	if err != nil || !media.EvaluateVersionAxes(current).Technical || media.EvaluateVersionAxes(current).Review {
		t.Fatal("technical did not remain separate", err)
	}
	snap := axesSnapshot(t, f)
	err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := a.RecordTechnicalTx(ctx, tx, saved, axesInput(v, *current.Output, media.TechnicalStream, "succeeded", "SPEC_CONFIRMED", 1))
		return err
	})
	if err == nil || !reflect.DeepEqual(snap, axesSnapshot(t, f)) {
		t.Fatal("committed/late result manufactured another technical fact", err)
	}
}

func TestWorkAxesTechnicalFailurePreservesOutputAndCannotBorrowMissingCheckpoint(t *testing.T) {
	for _, kind := range []string{"failed", "missing_checkpoint", "wrong_fence", "wrong_result"} {
		t.Run(kind, func(t *testing.T) {
			f, v, _, j := recoveredWorkOutputFixture(t)
			ctx := context.Background()
			view, err := f.service.ReadWorkVersion(ctx, f.session, f.wid, f.project, v.ID)
			if err != nil {
				t.Fatal(err)
			}
			cfg := axesConfig()
			base := cfg.VerifyTechnical
			resultID := identity.NewID()
			cfg.VerifyTechnical = func(ctx context.Context, tx *sql.Tx, target media.WorkVersionView, in media.AssessmentInput) (media.AssessmentEvidence, error) {
				p, err := base(ctx, tx, target, in)
				p.TechnicalResultID = resultID
				return p, err
			}
			a := NewWorkAssessments(f.transactions, f.service, cfg)
			before := axesSnapshot(t, f)
			err = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
				status, reason := "succeeded", "SPEC_CONFIRMED"
				if kind == "failed" {
					status, reason = "failed", "UNDECODABLE_OUTPUT"
				}
				_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: resultID, Status: status}, func(ctx context.Context, r workflow.JobResult) error {
					switch kind {
					case "wrong_fence":
						r.Fence++
					case "wrong_result":
						r.ID = identity.NewID()
					}
					_, err := a.RecordTechnicalTx(ctx, tx, r, axesInput(v, *view.Output, media.TechnicalStream, status, reason, 0))
					return err
				})
				return err
			})
			if kind != "failed" {
				if err == nil || !reflect.DeepEqual(before, axesSnapshot(t, f)) {
					t.Fatal("invalid source manufactured a technical result", kind, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			current, err := a.ReadMerchantAxes(ctx, f.session, f.wid, f.project, v.ID)
			if err != nil || current.Technical.State != "failed" || current.Output == nil || *current.Output != *view.Output || current.Acceptance.State != "unaccepted" {
				t.Fatal("failed technical fact changed immutable output or acceptance", err)
			}
		})
	}
}
