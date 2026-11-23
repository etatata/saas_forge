package billing

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/kernel"
)

type costMemory struct {
	CostStore
	event      *CostEvent
	receipts   []CostReceipt
	actions    map[string]CostActionRecord
	externalID string
}

func TestCostRecordingPreservesFullSupportedExternalIdentity(t *testing.T) {
	observation := costObservation()
	origin := CostOrigin{WorkspaceID: kernel.NewID(), SourceKind: "ai", SourceID: kernel.NewID(), UnitID: kernel.NewID(), Provider: "bailian", AccountRef: "test-account", Region: "cn-beijing", RequestKey: kernel.NewID(), Component: "generation", OccurredAt: observation.OccurredAt}
	proof := VerifiedCost{Origin: origin, CostObservation: observation, PolicyRef: "test:verified-cost-v1", ExternalID: strings.Repeat("x", 256)}
	command := CostCommand{WorkspaceID: origin.WorkspaceID, SourceKind: origin.SourceKind, SourceID: origin.SourceID, Component: origin.Component, ActionID: kernel.NewID(), EvidenceID: observation.EvidenceID, Kind: "observation"}
	m := &costMemory{actions: map[string]CostActionRecord{}}
	if _, err := RecordCostTx(context.Background(), m, command, func(context.Context, CostCommand) (VerifiedCost, error) { return proof, nil }); err != nil || m.externalID != proof.ExternalID {
		t.Fatal("AI-supported external identity was truncated or rejected", err)
	}
}

func (s *costMemory) CostNow(context.Context) (time.Time, error) {
	return time.Now().UTC().Truncate(time.Microsecond), nil
}
func (s *costMemory) LockCostIdentity(context.Context, CostOrigin, string) error { return nil }
func (s *costMemory) FindCostEvent(context.Context, CostOrigin) (CostEvent, bool, error) {
	if s.event == nil {
		return CostEvent{}, false, nil
	}
	return *s.event, true, nil
}
func (s *costMemory) FindExternalCost(context.Context, CostOrigin, string) (CostEvent, bool, error) {
	if s.externalID == "" {
		return CostEvent{}, false, nil
	}
	return *s.event, true, nil
}
func (s *costMemory) InsertCostEvent(_ context.Context, event CostEvent) error {
	s.event = &event
	return nil
}
func (s *costMemory) BindCostExternal(_ context.Context, _ CostEvent, id string, _ time.Time) error {
	if s.externalID != "" && s.externalID != id {
		return kernel.ErrConflict
	}
	s.externalID = id
	return nil
}
func (s *costMemory) FindCostAction(_ context.Context, action string) (CostActionRecord, bool, error) {
	r, ok := s.actions[action]
	return r, ok, nil
}
func (s *costMemory) FindCostEvidence(_ context.Context, _ CostOrigin, evidence string) (CostReceipt, bool, error) {
	for _, r := range s.receipts {
		if r.EvidenceID == evidence {
			return r, true, nil
		}
	}
	return CostReceipt{}, false, nil
}
func (s *costMemory) CurrentCostRevision(context.Context, string, string) (CostRevision, bool, error) {
	if len(s.receipts) == 0 {
		return CostRevision{}, false, nil
	}
	return s.receipts[len(s.receipts)-1].CostRevision, true, nil
}
func (s *costMemory) AppendCostReceipt(_ context.Context, r CostReceipt, expected int64) error {
	if int64(len(s.receipts)) != expected {
		return kernel.ErrConflict
	}
	s.receipts = append(s.receipts, r)
	return nil
}
func (s *costMemory) SaveCostAction(_ context.Context, action CostActionRecord) error {
	s.actions[action.Command.ActionID] = action
	return nil
}

func TestCostRecordingUsesStableRequestAndAppendsExternalAliasWithoutDuplicatingCost(t *testing.T) {
	ctx := context.Background()
	m := &costMemory{actions: map[string]CostActionRecord{}}
	observation := costObservation()
	origin := CostOrigin{WorkspaceID: kernel.NewID(), SourceKind: "ai", SourceID: kernel.NewID(), UnitID: kernel.NewID(), Provider: "bailian", AccountRef: "test-account", Region: "cn-beijing", RequestKey: kernel.NewID(), Component: "generation", OccurredAt: observation.OccurredAt}
	proof := VerifiedCost{Origin: origin, CostObservation: observation, PolicyRef: "test:verified-cost-v1"}
	command := CostCommand{WorkspaceID: origin.WorkspaceID, SourceKind: origin.SourceKind, SourceID: origin.SourceID, Component: origin.Component, ActionID: kernel.NewID(), EvidenceID: observation.EvidenceID, Kind: "observation"}
	verify := func(context.Context, CostCommand) (VerifiedCost, error) { return proof, nil }
	one, err := RecordCostTx(ctx, m, command, verify)
	if err != nil || one.Actual != nil || len(m.receipts) != 1 {
		t.Fatal(one, err)
	}
	proof.ExternalID = "test-provider-job"
	two, err := RecordCostTx(ctx, m, command, verify)
	if err != nil || two.ID != one.ID || m.externalID != proof.ExternalID || len(m.receipts) != 1 {
		t.Fatal("external association created second cost", two, err)
	}
	command.ActionID = kernel.NewID()
	if three, err := RecordCostTx(ctx, m, command, verify); err != nil || three.ID != one.ID || len(m.receipts) != 1 || len(m.actions) != 2 {
		t.Fatal("new action duplicated original evidence", three, err)
	}
	proof.CostObservation.State, proof.CostObservation.Actual, proof.EvidenceID = "provider_reported", costNumber("3.4"), kernel.NewID()
	command.ActionID, command.EvidenceID = kernel.NewID(), proof.EvidenceID
	if _, err := RecordCostTx(ctx, m, command, verify); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("stale revision accepted", err)
	}
	command.ExpectedRevision = 1
	four, err := RecordCostTx(ctx, m, command, verify)
	if err != nil || four.Event.ID != one.Event.ID || four.Revision != 2 || *four.Actual != "3.4" || len(m.receipts) != 2 {
		t.Fatal("actual observation lost original cost identity", four, err)
	}
	proof.Origin.WorkspaceID = kernel.NewID()
	if _, err := RecordCostTx(ctx, m, command, verify); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("foreign proof accepted", err)
	}
	if _, err := RecordCostTx(ctx, m, command, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("unverified financial fact accepted", err)
	}
}
