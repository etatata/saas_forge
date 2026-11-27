package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"saasforge.local/backend/internal/kernel"
)

type repairExecutionMemory struct {
	*budgetMemory
	authority *RepairExecutionAuthority
	attempts  map[string]Attempt
	uses      map[string]RepairExecutionConsumption
}

func (m *repairExecutionMemory) FindRepairExecutionAuthority(context.Context, string, string) (RepairExecutionAuthority, bool, error) {
	if m.authority == nil {
		return RepairExecutionAuthority{}, false, nil
	}
	return *m.authority, true, nil
}
func (m *repairExecutionMemory) InsertRepairExecutionAuthority(_ context.Context, a RepairExecutionAuthority) error {
	m.authority = &a
	return nil
}
func (m *repairExecutionMemory) LockAttempt(_ context.Context, wid, id string) (Attempt, bool, error) {
	a, ok := m.attempts[id]
	return a, ok, nil
}
func (m *repairExecutionMemory) FindRepairExecutionConsumption(_ context.Context, wid, id string) (RepairExecutionConsumption, bool, error) {
	for _, c := range m.uses {
		if c.WorkspaceID == wid && c.AttemptID == id {
			return c, true, nil
		}
	}
	return RepairExecutionConsumption{}, false, nil
}
func (m *repairExecutionMemory) RepairExecutionStageUsed(_ context.Context, wid, id, capability string) (bool, error) {
	_, ok := m.uses[capability]
	return ok, nil
}
func (m *repairExecutionMemory) InsertRepairExecutionConsumption(_ context.Context, c RepairExecutionConsumption) error {
	m.uses[c.CapabilityCode] = c
	return nil
}
func repairExecutionFixture() (ExecutionBudgetPolicy, RepairExecutionAuthority, *repairExecutionMemory) {
	p := ExecutionBudgetPolicy{Reference: "m1-live-validation-20261114", ProfileDigest: strings.Repeat("a", 64), LimitMicros: 50000000, MaxCalls: 9, InitialCalls: 3, InitialMicros: 400542, AccountSlots: 1, Provider: "bailian", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing"}
	a := RepairExecutionAuthority{ID: kernel.NewID(), WorkspaceID: kernel.NewID(), TaskID: kernel.NewID(), RequestID: kernel.NewID(), RunID: kernel.NewID(), UnitID: kernel.NewID(), Reference: p.Reference, ProfileDigest: strings.Repeat("b", 64), SourceDigest: strings.Repeat("c", 64), CompilerRule: "shot-compiler-v1", ExpectedCalls: 9, ExpectedMicros: 9400542}
	for n, capability := range []string{"image.generate", "video.image_to_video"} {
		selection := AttemptSelection{CapabilityID: kernel.NewID(), CapabilityVersionID: kernel.NewID(), CapabilityCode: capability, TierID: kernel.NewID(), TierVersionID: kernel.NewID(), AssignmentID: kernel.NewID(), AssignmentVersionID: kernel.NewID(), RouteID: kernel.NewID(), RouteVersionID: kernel.NewID(), Provider: p.Provider, AccountRef: p.AccountRef, Region: p.Region, Model: []string{"qwen-image-2.0-2026-03-03", "wan2.7-i2v-2026-04-25"}[n]}
		a.Stages = append(a.Stages, RepairExecutionStage{Selection: selection, VerificationID: kernel.NewID(), ConstraintsDigest: strings.Repeat("d", 64), MaxMicros: []int64{200000, 3600000}[n]})
	}
	m := &repairExecutionMemory{budgetMemory: &budgetMemory{policy: p, configured: true, used: ExecutionBudgetUsage{Calls: 9, Micros: 9400542}, holds: map[string]ExecutionReservation{}}, attempts: map[string]Attempt{}, uses: map[string]RepairExecutionConsumption{}}
	return p, a, m
}
func repairExecutionAttempt(m *repairExecutionMemory, a RepairExecutionAuthority, stage int) ExecutionReservation {
	s := a.Stages[stage]
	id := kernel.NewID()
	m.attempts[id] = Attempt{ID: id, AttemptInput: AttemptInput{WorkspaceID: a.WorkspaceID, RunID: a.RunID, UnitID: a.UnitID, JobID: kernel.NewID(), Number: 1, Selection: s.Selection, Metadata: AttemptMetadata{CompilationRule: a.CompilerRule, CompilationDigest: strings.Repeat("e", 64), ExecutionVerificationID: s.VerificationID, ExecutionConstraintsDigest: s.ConstraintsDigest}}}
	return ExecutionReservation{WorkspaceID: a.WorkspaceID, AttemptID: id, Reference: a.Reference, Micros: s.MaxMicros}
}
func TestRepairExecutionKeepsOriginalBudgetAndOnlyConsumesEachAuthorizedStageOnce(t *testing.T) {
	ctx := context.Background()
	p, a, m := repairExecutionFixture()
	verified := 0
	verify := func(context.Context, RepairExecutionAuthority) error { verified++; return nil }
	if e := AuthorizeRepairExecutionTx(ctx, m, p, a, verify); e != nil {
		t.Fatal(e)
	}
	if m.used.Calls != 9 || m.used.Micros != 9400542 || m.policy != p {
		t.Fatal("authority reset original usage")
	}
	if e := ReserveExecutionTx(ctx, m, p, ExecutionReservation{WorkspaceID: a.WorkspaceID, AttemptID: kernel.NewID(), Reference: p.Reference, Micros: 1}); !errors.Is(e, ErrExecutionBudget) {
		t.Fatal("ordinary caller borrowed repair authority", e)
	}
	for stage := range a.Stages {
		r := repairExecutionAttempt(m, a, stage)
		if e := ReserveRepairExecutionTx(ctx, m, p, a.ID, a.ProfileDigest, r); e != nil {
			t.Fatal(e)
		}
		if e := ReserveRepairExecutionTx(ctx, m, p, a.ID, a.ProfileDigest, r); e != nil {
			t.Fatal("replay spent twice", e)
		}
		if e := ReserveRepairExecutionTx(ctx, m, p, a.ID, a.ProfileDigest, repairExecutionAttempt(m, a, stage)); !errors.Is(e, ErrExecutionBudget) {
			t.Fatal("same stage gained a second call", e)
		}
	}
	if m.used.Calls != 11 || m.used.Micros != 13200542 || len(m.holds) != 2 || m.policy != p {
		t.Fatal("cumulative budget drift", m.used)
	}
	if e := AuthorizeRepairExecutionTx(ctx, m, p, a, verify); e != nil || verified != 2 {
		t.Fatal("authority replay skipped source verification", e, verified)
	}
}
func TestRepairExecutionRejectsDifferentScopeProofAndOccupiedOrOverBudgetAccount(t *testing.T) {
	for _, mode := range []string{"profile", "run", "selection", "proof", "amount", "unknown", "money"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			p, a, m := repairExecutionFixture()
			if e := AuthorizeRepairExecutionTx(ctx, m, p, a, func(context.Context, RepairExecutionAuthority) error { return nil }); e != nil {
				t.Fatal(e)
			}
			r := repairExecutionAttempt(m, a, 0)
			attempt := m.attempts[r.AttemptID]
			profile := a.ProfileDigest
			switch mode {
			case "profile":
				profile = strings.Repeat("f", 64)
			case "run":
				attempt.RunID = kernel.NewID()
			case "selection":
				attempt.Selection.TierVersionID = kernel.NewID()
			case "proof":
				attempt.Metadata.ExecutionVerificationID = kernel.NewID()
			case "amount":
				r.Micros--
			case "unknown":
				m.unknown = true
			case "money":
				m.used.Micros = 49900001
			}
			m.attempts[r.AttemptID] = attempt
			before := m.used
			if e := ReserveRepairExecutionTx(ctx, m, p, a.ID, profile, r); e == nil {
				t.Fatal("changed scope or budget accepted")
			}
			if m.used != before || len(m.holds) != 0 || len(m.uses) != 0 {
				t.Fatal("rejected call spent authority")
			}
		})
	}
}
func TestRepairExecutionAuthorizationRequiresCurrentSourceAndExactExistingBudget(t *testing.T) {
	ctx := context.Background()
	p, a, m := repairExecutionFixture()
	reject := func(context.Context, RepairExecutionAuthority) error { return kernel.ErrForbidden }
	if e := AuthorizeRepairExecutionTx(ctx, m, p, a, reject); !errors.Is(e, kernel.ErrForbidden) || m.authority != nil {
		t.Fatal("unverified source authorized", e)
	}
	a.ExpectedCalls--
	if e := AuthorizeRepairExecutionTx(ctx, m, p, a, func(context.Context, RepairExecutionAuthority) error { return nil }); e == nil || m.authority != nil {
		t.Fatal("stale counter authorized", e)
	}
	a.ExpectedCalls++
	p.ProfileDigest = strings.Repeat("f", 64)
	if e := AuthorizeRepairExecutionTx(ctx, m, p, a, func(context.Context, RepairExecutionAuthority) error { return nil }); e == nil || m.authority != nil {
		t.Fatal("changed original profile authorized", e)
	}
}

// A catalog-source authority survives the new first frame, while the final
// request proof still rejects substituting that frame under an old request.
func TestRepairExecutionCatalogSourceAllowsFreshFrameWithStrictActualRequestProof(t *testing.T) {
	ctx := context.Background()
	budget, authority, store := repairExecutionFixture()
	stage := authority.Stages[1]
	prompt := "synthetic product stays on the table"
	policy := RequestConstraints{Version: 1, VerificationID: stage.VerificationID, SourceDigest: strings.Repeat("a", 64), Model: stage.Selection.Model, Mode: "first_frame_video", PromptDigest: RequestPromptDigest(prompt), Duration: 6, Resolution: "720P"}
	makeRequest := func(pixel color.RGBA) (RequestConstraints, RequestShape) {
		img := image.NewRGBA(image.Rect(0, 0, 1, 1))
		img.SetRGBA(0, 0, pixel)
		var buf bytes.Buffer
		if e := png.Encode(&buf, img); e != nil {
			t.Fatal(e)
		}
		id, version := kernel.NewID(), kernel.NewID()
		digest := RequestPromptDigest(string(buf.Bytes()))
		refs := ReferencePolicy{Rule: ReferenceBindingV1, ScopeDigest: strings.Repeat("c", 64), Bindings: []ReferenceBinding{{Position: 0, Kind: "file", EntityID: id, VersionID: version, FileVersionID: version, MediaKind: "image", Role: "first_frame", Purpose: "marketing", Region: "CN", Digest: digest}}}
		p := policy
		p.ReferenceDigest = ReferencePolicyDigest(refs)
		request := RequestShape{Mode: p.Mode, Prompt: prompt, Resolution: p.Resolution, Duration: p.Duration, References: []MediaInput{{Kind: "image", Role: "first_frame", URL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), SourceVersionID: version, ContentDigest: digest}}, Binding: &refs}
		if e := ValidateRequestShape(request, p.Model, &p); e != nil {
			t.Fatal("independently valid exact-frame request rejected", e)
		}
		return p, request
	}
	old, _ := makeRequest(color.RGBA{R: 255, A: 255})
	fresh, freshRequest := makeRequest(color.RGBA{B: 255, A: 255})
	if old.SourceDigest != fresh.SourceDigest || old.Model != fresh.Model || old.VerificationID != fresh.VerificationID || old.Duration != fresh.Duration {
		t.Fatal("capability or commercial scope drift")
	}
	oldDigest, freshDigest := RequestConstraintsDigest(old), RequestConstraintsDigest(fresh)
	if oldDigest == freshDigest {
		t.Fatal("new exact frame lost from the actual request proof")
	}
	authority.Stages[1].ConstraintsDigest = ""
	authority.Stages[1].ConstraintSourceDigest = policy.SourceDigest
	if e := AuthorizeRepairExecutionTx(ctx, store, budget, authority, func(context.Context, RepairExecutionAuthority) error { return nil }); e != nil {
		t.Fatal(e)
	}
	reservation := repairExecutionAttempt(store, authority, 1)
	attempt := store.attempts[reservation.AttemptID]
	attempt.Metadata.ExecutionConstraintsDigest = freshDigest
	attempt.Metadata.ExecutionSourceDigest = policy.SourceDigest
	store.attempts[attempt.ID] = attempt

	if e := ValidateRequestShape(freshRequest, fresh.Model, &old); !errors.Is(e, ErrRequestConstraints) {
		t.Fatal("old final proof allowed a substituted frame", e)
	}
	attempt.Metadata.ExecutionSourceDigest = strings.Repeat("f", 64)
	store.attempts[attempt.ID] = attempt
	if e := ReserveRepairExecutionTx(ctx, store, budget, authority.ID, authority.ProfileDigest, reservation); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("different capability source allowed", e)
	}
	attempt.Metadata.ExecutionSourceDigest = policy.SourceDigest
	store.attempts[attempt.ID] = attempt
	if e := ReserveRepairExecutionTx(ctx, store, budget, authority.ID, authority.ProfileDigest, reservation); e != nil {
		t.Fatal("legitimate generated first frame required a predicted final digest", e)
	}
	if len(store.holds) != 1 || store.used.Calls != 10 {
		t.Fatal("source authorization spent more than one call")
	}
}
