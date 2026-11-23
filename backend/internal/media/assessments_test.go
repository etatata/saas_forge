package media

import (
	"context"
	"strings"
	"testing"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

type assessmentMemory struct {
	outputMemory
	heads  map[string]AssessmentHead
	events []AssessmentEvent
	outbox []string
}

func (m *assessmentMemory) FindWorkVersion(ctx context.Context, wid, id string) (WorkVersion, bool, error) {
	v, err := m.LockWorkVersion(ctx, wid, id)
	return v, err == nil, err
}
func (m *assessmentMemory) LockAssessmentVersion(ctx context.Context, wid, id string) (WorkVersion, error) {
	return m.LockWorkVersion(ctx, wid, id)
}
func (m *assessmentMemory) FindAssessmentHead(_ context.Context, wid, version, stream string) (AssessmentHead, bool, error) {
	v, ok := m.heads[wid+version+stream]
	return v, ok, nil
}
func (m *assessmentMemory) FindAssessmentAction(_ context.Context, wid string, actor AssessmentActor, action string) (AssessmentEvent, bool, error) {
	for _, e := range m.events {
		if e.WorkspaceID == wid && e.Actor == actor && e.Input.ActionID == action {
			return e, true, nil
		}
	}
	return AssessmentEvent{}, false, nil
}
func (m *assessmentMemory) FindTechnicalAssessment(_ context.Context, wid, result string) (AssessmentEvent, bool, error) {
	for _, e := range m.events {
		if e.WorkspaceID == wid && e.Evidence.TechnicalResultID == result {
			return e, true, nil
		}
	}
	return AssessmentEvent{}, false, nil
}
func (m *assessmentMemory) InsertAssessmentEvent(_ context.Context, e AssessmentEvent) error {
	m.events = append(m.events, e)
	return nil
}
func (m *assessmentMemory) AdvanceAssessmentHead(_ context.Context, e AssessmentEvent, _ int64) error {
	if m.heads == nil {
		m.heads = map[string]AssessmentHead{}
	}
	m.heads[e.WorkspaceID+e.Input.WorkVersionID+e.Input.Stream] = AssessmentHead{State: e.Input.State, EventID: e.ID, ReasonCode: e.Input.ReasonCode, ReasonClass: e.ReasonClass, PolicyRef: e.Evidence.PolicyRef, Revision: e.Revision}
	return nil
}
func (m *assessmentMemory) AppendAssessmentOutbox(_ context.Context, e AssessmentEvent) error {
	m.outbox = append(m.outbox, e.ID)
	return nil
}

func assessmentFixture(t *testing.T) (*assessmentMemory, WorkVersion, WorkOutput) {
	t.Helper()
	m := &assessmentMemory{}
	ctx := context.Background()
	v, err := PrepareWorkVersionTx(ctx, m, workSourceFixture())
	if err != nil {
		t.Fatal(err)
	}
	f := &fileIdentityMemory{fact: filevault.ReadyFileVersion{WorkspaceID: v.WorkspaceID, FileID: kernel.NewID(), VersionID: kernel.NewID(), SHA256: strings.Repeat("c", 64), Kind: "video", ByteSize: 64}}
	o, err := BindWorkOutputTx(ctx, m, f, v.WorkspaceID, v.ID, OutputPublication{RunID: v.RunID, GraphID: v.GraphID, NodeKey: v.NodeKey, JobID: kernel.NewID(), ResultID: kernel.NewID(), Cycle: 1, Fence: 1}, FileReference{FileID: f.fact.FileID, VersionID: f.fact.VersionID})
	if err != nil {
		t.Fatal(err)
	}
	return m, v, o
}
func recordAssessmentFixture(t *testing.T, m *assessmentMemory, v WorkVersion, o WorkOutput, stream, state, reason string) {
	t.Helper()
	ctx := context.Background()
	head, _, _ := m.FindAssessmentHead(ctx, v.WorkspaceID, v.ID, stream)
	in := AssessmentInput{ActionID: kernel.NewID(), WorkVersionID: v.ID, FileID: o.File.FileID, FileVersionID: o.File.VersionID, FileSHA256: o.File.SHA256, Stream: stream, State: state, ReasonCode: reason, EvidenceID: kernel.NewID(), ExpectedRevision: head.Revision}
	actor := AssessmentActor{Domain: "system", ProducerRef: "synthetic-verifier"}
	if stream == ManualReviewStream || stream == QualityStream {
		actor = AssessmentActor{Domain: "admin", ID: kernel.NewID()}
	}
	if stream == AcceptanceStream {
		actor = AssessmentActor{Domain: "merchant", ID: kernel.NewID()}
	}
	at, _ := m.DBNow(ctx)
	proof := AssessmentEvidence{WorkVersionID: v.ID, FileID: in.FileID, FileVersionID: in.FileVersionID, FileSHA256: in.FileSHA256, SpecDigest: v.SpecDigest, Stream: stream, State: state, EvidenceID: in.EvidenceID, EvidenceDigest: strings.Repeat("d", 64), PolicyRef: "synthetic-policy-v1", ExpectedRevision: in.ExpectedRevision, OccurredAt: at}
	if stream == TechnicalStream {
		proof.TechnicalResultID = kernel.NewID()
	}
	if _, err := RecordAssessmentTx(ctx, m, v.WorkspaceID, actor, in, proof); err != nil {
		t.Fatal("assessment was not recorded", stream, err)
	}
}

func TestVersionAxesDoNotInferQualityOrAcceptanceFromPlayback(t *testing.T) {
	m, v, o := assessmentFixture(t)
	ctx := context.Background()
	a, err := ReadVersionAxesTx(ctx, m, v.WorkspaceID, v.ID)
	if err != nil || a.Technical.State != "pending" || a.Review.Machine.State != "unknown" || a.Quality.State != "unreviewed" || a.Acceptance.State != "unaccepted" {
		t.Fatal("new version inherited or inferred assessment", err)
	}
	recordAssessmentFixture(t, m, v, o, TechnicalStream, "succeeded", "SPEC_CONFIRMED")
	a, err = ReadVersionAxesTx(ctx, m, v.WorkspaceID, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	gate := EvaluateVersionAxes(a)
	if !gate.Technical || gate.Review || gate.Quality || gate.Accepted {
		t.Fatal("technical success or playback implied another axis", gate)
	}
	recordAssessmentFixture(t, m, v, o, MachineReviewStream, "unavailable", "SERVICE_UNAVAILABLE")
	recordAssessmentFixture(t, m, v, o, ManualReviewStream, "passed", "POLICY_CONFIRMED")
	recordAssessmentFixture(t, m, v, o, QualityStream, "defect", "PRICE_MISMATCH")
	recordAssessmentFixture(t, m, v, o, AcceptanceStream, "needs_repair", "PRICE_MISMATCH")
	a, err = ReadVersionAxesTx(ctx, m, v.WorkspaceID, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	gate = EvaluateVersionAxes(a)
	if !gate.Technical || gate.Review || gate.Quality || gate.Accepted || a.Acceptance.ReasonClass != "objective" {
		t.Fatal("manual review or quality overwrote independent facts", gate)
	}
}

func TestVersionAxesManualRejectionAndAcceptedGateStayIndependent(t *testing.T) {
	m, v, o := assessmentFixture(t)
	ctx := context.Background()
	for _, fact := range [][3]string{{TechnicalStream, "succeeded", "SPEC_CONFIRMED"}, {MachineReviewStream, "passed", "POLICY_CONFIRMED"}, {QualityStream, "passed", "CONFIRMED_FACTS_MATCH"}, {AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE"}} {
		recordAssessmentFixture(t, m, v, o, fact[0], fact[1], fact[2])
	}
	if _, err := RequireAcceptedVersionAxesTx(ctx, m, v.WorkspaceID, v.ID); err != nil {
		t.Fatal("fully explicit facts failed axes-only gate", err)
	}
	recordAssessmentFixture(t, m, v, o, ManualReviewStream, "rejected", "POLICY_REJECTED")
	a, err := ReadVersionAxesTx(ctx, m, v.WorkspaceID, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	gate := EvaluateVersionAxes(a)
	if gate.Review || !gate.Technical || !gate.Quality || !gate.Accepted {
		t.Fatal("manual rejection changed unrelated axes", gate)
	}
	if _, err := RequireAcceptedVersionAxesTx(ctx, m, v.WorkspaceID, v.ID); err == nil {
		t.Fatal("manual rejection did not restrict gate")
	}
}
func TestVersionAxesReasonPolicyNeverTreatsSubjectivePreferenceAsObjectiveDefect(t *testing.T) {
	for _, test := range []struct {
		stream, state, reason, class string
		valid                        bool
	}{
		{QualityStream, "defect", "SUBJECTIVE_PREFERENCE", "", false},
		{AcceptanceStream, "declined", "SUBJECTIVE_PREFERENCE", "subjective", true},
		{AcceptanceStream, "needs_repair", "PRICE_MISMATCH", "objective", true},
		{AcceptanceStream, "accepted", "NOT_ADOPTED", "", false},
		{ManualReviewStream, "unavailable", "SERVICE_UNAVAILABLE", "", false},
		{MachineReviewStream, "unavailable", "SERVICE_UNAVAILABLE", "unavailable", true},
	} {
		class, ok := assessmentReason(test.stream, test.state, test.reason)
		if class != test.class || ok != test.valid {
			t.Fatal("reason classification drift", test, class, ok)
		}
	}
}
