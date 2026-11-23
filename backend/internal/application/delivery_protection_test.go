package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type deliveryTestStore struct {
	billing.DeliveryProtectionStore
	now time.Time
}

func (s deliveryTestStore) DBNow(context.Context) (time.Time, error) { return s.now, nil }

type deliveryFixture struct {
	f           admissionFixture
	ref         billing.DeliveryResource
	quote, line string
	fact        billing.SettlementFact
	at          time.Time
}

func exactDeliveryFixture(t *testing.T, existing ...admissionFixture) deliveryFixture {
	t.Helper()
	f, g := deliveryGraphFixture(t, existing...)
	return deliveryFixtureForGraph(t, f, g)
}

func deliveryFixtureForGraph(t *testing.T, f admissionFixture, g workflow.DAG) deliveryFixture {
	t.Helper()
	ctx := context.Background()
	v, e := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if e != nil {
		t.Fatal(e)
	}
	file, version := workMetadataFileFixture(t, f)
	_, out, e := publishWorkOutput(ctx, f, claimCompose(t, f), kernel.NewID(), v.ID, media.FileReference{FileID: file, VersionID: version})
	if e != nil {
		t.Fatal(e)
	}
	var quote, line string
	if e = f.db.QueryRow(`SELECT substring(business_key from 7),'primary' FROM billing_units WHERE id=$1`, g.Scope.UnitID).Scan(&quote, &line); e != nil {
		t.Fatal(e)
	}
	fact := billing.SettlementFact{Kind: "complete", Reason: "initial", LogicalUnitID: kernel.NewID(), RepairScopeID: kernel.NewID(), OutputID: kernel.NewID(), OutputDigest: strings.Repeat("a", 64), Quantity: "1", PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}
	return deliveryFixture{f: f, ref: billing.DeliveryResource{WorkVersionID: v.ID, FileID: file, FileVersionID: version, SHA256: out.File.SHA256}, quote: quote, line: line, fact: fact, at: time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)}
}
func (d deliveryFixture) fees(_ context.Context, wid, unit, line, proof string) (billing.SettlementFact, error) {
	if wid != d.f.wid || line != d.line || proof != d.fact.ProofID {
		return billing.SettlementFact{}, kernel.ErrConflict
	}
	return d.fact, nil
}
func (d deliveryFixture) within(fn func(billing.DeliveryProtectionStore) error) error {
	return d.f.transactions.WithWorkspaceTx(context.Background(), d.f.session, d.f.wid, func(tx *sql.Tx) error {
		s, ok := any(billingstore.New(tx)).(billing.DeliveryProtectionStore)
		if !ok {
			return billing.ErrUnavailable
		}
		return fn(deliveryTestStore{DeliveryProtectionStore: s, now: d.at})
	})
}
func (d deliveryFixture) binding(tx *sql.Tx) billing.DeliveryBindingVerifier {
	return func(ctx context.Context, wid string, ref billing.DeliveryResource, source billing.DeliverySource) error {
		s := mediastore.New(tx)
		v, found, e := s.FindWorkVersion(ctx, wid, ref.WorkVersionID)
		if e != nil {
			return e
		}
		if !found || v.ProjectID != d.f.project {
			return kernel.ErrNotFound
		}
		o, found, e := s.FindWorkOutput(ctx, wid, v.ID)
		if e != nil {
			return e
		}
		if !found || ref.FileID != o.File.FileID || ref.FileVersionID != o.File.VersionID || ref.SHA256 != o.File.SHA256 {
			return kernel.ErrConflict
		}
		var unit string
		if e = tx.QueryRowContext(ctx, `SELECT billing_unit_id::text FROM workflow_runs WHERE workspace_id=$1 AND id=$2`, wid, v.RunID).Scan(&unit); e != nil {
			return e
		}
		if unit != source.UnitID || source.QuoteID != d.quote || source.Fact != d.fact {
			return kernel.ErrConflict
		}
		return nil
	}
}
func (d deliveryFixture) protect(action string) (billing.PendingDelivery, error) {
	var p billing.PendingDelivery
	e := d.f.transactions.WithWorkspaceTx(context.Background(), d.f.session, d.f.wid, func(tx *sql.Tx) error {
		s, ok := any(billingstore.New(tx)).(billing.DeliveryProtectionStore)
		if !ok {
			return billing.ErrUnavailable
		}
		var e error
		p, e = d.f.service.billing.ProtectDeliveryTx(context.Background(), deliveryTestStore{s, d.at}, d.f.wid, d.ref, d.quote, d.line, action, d.fact.ProofID, d.fees, d.binding(tx))
		return e
	})
	return p, e
}
func (d deliveryFixture) requireFunding(ref billing.DeliveryResource, quote string) error {
	ctx := context.Background()
	return d.f.transactions.WithWorkspaceTx(ctx, d.f.session, d.f.wid, func(tx *sql.Tx) error {
		store := deliveryTestStore{DeliveryProtectionStore: billingstore.New(tx), now: d.at}
		return d.f.service.billing.RequireDeliveryFundingTx(ctx, store, d.f.wid, ref, quote, d.line, d.fact.ProofID, d.binding(tx))
	})
}
func TestExactDeliveryProtectionPinsSourceAndReconcilesOnce(t *testing.T) {
	d := exactDeliveryFixture(t)
	if err := d.requireFunding(d.ref, d.quote); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("unallocated wallet balance conferred file access", err)
	}
	p, e := d.protect(kernel.NewID())
	if e != nil || p.State != "pending" || p.Expected.Charged <= 0 {
		t.Fatal(p, e)
	}
	if err := d.requireFunding(d.ref, d.quote); err != nil {
		t.Fatal("current exact protected funding denied", err)
	}
	if err := d.requireFunding(d.ref, kernel.NewID()); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("funding accepted under a different quote", err)
	}
	replay, e := d.protect(kernel.NewID())
	if e != nil || replay.ID != p.ID || !replay.Deadline.Equal(p.Deadline) {
		t.Fatal("replay changed protection", replay, e)
	}
	var r billing.SettlementReceipt
	e = d.within(func(s billing.DeliveryProtectionStore) error {
		var e error
		r, e = d.f.service.billing.ReconcileDeliveryTx(context.Background(), s, d.f.wid, d.fact.ProofID, d.fees)
		return e
	})
	if e != nil || r.Charged != p.Expected.Charged {
		t.Fatal(r, e)
	}
	if err := d.requireFunding(d.ref, d.quote); err != nil {
		t.Fatal("current exact settled funding denied", err)
	}
	other := d.ref
	other.FileVersionID = kernel.NewID()
	if err := d.requireFunding(other, d.quote); err == nil {
		t.Fatal("settled funding for another file version was reused")
	}
	e = d.within(func(s billing.DeliveryProtectionStore) error {
		again, e := d.f.service.billing.ReconcileDeliveryTx(context.Background(), s, d.f.wid, d.fact.ProofID, d.fees)
		if e == nil && again.ActionID != r.ActionID {
			t.Fatal("duplicate settlement identity")
		}
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
}
func TestExactDeliveryProtectionExpiryClosesWithoutLateCharge(t *testing.T) {
	d := exactDeliveryFixture(t)
	p, e := d.protect(kernel.NewID())
	if e != nil {
		t.Fatal(e)
	}
	d.at = p.Deadline
	if err := d.requireFunding(d.ref, d.quote); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("expired funding authorized new delivery", err)
	}
	auditProof := kernel.NewID()
	auth := func(context.Context, string, billing.PendingDelivery) (billing.DeliveryClosureEvidence, error) {
		return billing.DeliveryClosureEvidence{ActorID: d.f.session.UserID, ProofID: auditProof, PolicyVersion: billing.M1DeliveryProtectionPolicy}, nil
	}
	e = d.within(func(s billing.DeliveryProtectionStore) error {
		_, e := d.f.service.billing.ReconcileDeliveryTx(context.Background(), s, d.f.wid, d.fact.ProofID, d.fees)
		return e
	})
	if !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("expired protection settled", e)
	}
	e = d.within(func(s billing.DeliveryProtectionStore) error {
		out, e := d.f.service.billing.CloseDeliveryProtectionTx(context.Background(), s, d.f.wid, d.fact.ProofID, kernel.NewID(), auth)
		if e == nil && out.State != "closed" {
			t.Fatal(out)
		}
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	if err := d.requireFunding(d.ref, d.quote); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("closed waived funding authorized new delivery", err)
	}
	e = d.within(func(s billing.DeliveryProtectionStore) error {
		r, e := d.f.service.billing.ApplySettlementTx(context.Background(), s, d.f.wid, d.quote, d.line, kernel.NewID(), d.fact.ProofID, d.fees)
		if e == nil && (r.Charged != 0 || r.WaivedCredits != p.Expected.Charged) {
			t.Fatal("late charge", r)
		}
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
}

func deliveryGraphFixture(t *testing.T, existing ...admissionFixture) (admissionFixture, workflow.DAG) {
	t.Helper()
	ctx := context.Background()
	var f admissionFixture
	var q QuoteRequest
	if len(existing) == 0 {
		f, q, _, _ = confirmationFixture(t)
	} else {
		f = existing[0]
		draft := f.save(t, "quoted-input", "合成保护输入", "0")
		admitted, e := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "send"})
		if e != nil {
			t.Fatal(e)
		}
		var intent creation.StageIntent
		if e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			var e error
			intent, e = f.creation.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: admitted.VideoTaskID, Stage: "production"})
			return e
		}); e != nil {
			t.Fatal(e)
		}
		var tier string
		if e = f.db.QueryRow(`SELECT tier_id::text FROM platform_capability_tier_versions WHERE state='published' ORDER BY created_at,id LIMIT 1`).Scan(&tier); e != nil {
			t.Fatal(e)
		}
		q = QuoteRequest{WorkspaceID: f.wid, ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, TierID: tier}
	}
	return f, prepareDeliveryFixtureGraph(t, f, q)
}

func prepareDeliveryFixtureGraph(t *testing.T, f admissionFixture, q QuoteRequest) workflow.DAG {
	t.Helper()
	ctx := context.Background()
	q.ID = "delivery-lines-" + kernel.NewID()
	q.Lines = []QuoteLineRequest{{Key: "primary", TierID: q.TierID, Quantity: "1"}, {Key: "other", TierID: q.TierID, Quantity: "1"}}
	q.TierID = ""
	q.Quantity = ""
	if _, e := f.service.CreateQuote(ctx, f.session, q); e != nil {
		t.Fatal(e)
	}
	if e := f.service.billing.Grant(ctx, f.session, f.wid, "delivery-fixture:"+f.wid, 100); e != nil {
		t.Fatal(e)
	}
	if e := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, q.ID, "delivery-fixture"); e != nil {
		t.Fatal(e)
	}
	return installDeliveryFixtureGraph(t, f)
}

func installDeliveryFixtureGraph(t *testing.T, f admissionFixture) workflow.DAG {
	t.Helper()
	ctx := context.Background()
	leases := workflowstore.NewLeases(f.transactions)
	j, found, e := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	var g workflow.DAG
	e = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		_, e := workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			var e error
			g, e = workflow.InstallDAGTx(ctx, workflowstore.New(tx), r, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "compose", Kind: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}})
			return e
		})
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	return g
}
func TestExactDeliveryPendingActionCannotBeReassigned(t *testing.T) {
	d := exactDeliveryFixture(t)
	d.fact.Quantity = "0.05"
	action := kernel.NewID()
	if _, e := d.protect(action); e != nil {
		t.Fatal(e)
	}
	other := d
	other.fact.ProofID = kernel.NewID()
	other.fact.LogicalUnitID = kernel.NewID()
	if _, e := other.protect(action); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("pending action rebound", e)
	}
	other.line = "other"
	e := other.within(func(s billing.DeliveryProtectionStore) error {
		_, e := other.f.service.billing.ApplySettlementTx(context.Background(), s, other.f.wid, other.quote, other.line, action, other.fact.ProofID, other.fees)
		return e
	})
	if !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("ordinary completion stole pending action", e)
	}
}
func TestExactDeliveryOtherLineCanReleaseUnprotectedRemainder(t *testing.T) {
	d := exactDeliveryFixture(t)
	d.fact.Quantity = "0.05"
	if _, e := d.protect(kernel.NewID()); e != nil {
		t.Fatal(e)
	}
	closeFact := billing.SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}
	e := d.within(func(s billing.DeliveryProtectionStore) error {
		r, e := d.f.service.billing.ApplySettlementTx(context.Background(), s, d.f.wid, d.quote, "other", kernel.NewID(), closeFact.ProofID, func(context.Context, string, string, string, string) (billing.SettlementFact, error) {
			return closeFact, nil
		})
		if e == nil && r.Released != 10 {
			t.Fatal(r)
		}
		return e
	})
	if e != nil {
		t.Fatal("unrelated line blocked", e)
	}
}
func TestExactDeliverySameProofInTwoWorkspacesRemainsIsolated(t *testing.T) {
	first := exactDeliveryFixture(t)
	f := first.f
	w, e := f.auth.WorkspaceService(f.session).CreateWorkspace(context.Background(), kernel.Actor{Domain: f.session.IdentityDomain, UserID: f.session.UserID}, "second protection workspace", "second-protection-workspace")
	if e != nil {
		t.Fatal(e)
	}
	f.wid = w.WorkspaceID
	if e = f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		var e error
		f.project, _, e = f.creation.CreateProject(context.Background(), creationstore.New(tx, creationstore.References{}), f.wid, f.session.UserID, "second protection project", "second-protection-project")
		return e
	}); e != nil {
		t.Fatal(e)
	}
	second := exactDeliveryFixture(t, f)
	second.fact.ProofID = first.fact.ProofID
	for _, d := range []deliveryFixture{first, second} {
		if _, e := d.protect(kernel.NewID()); e != nil {
			t.Fatal(e)
		}
	}
	for _, d := range []deliveryFixture{first, second} {
		if _, e := d.protect(kernel.NewID()); e != nil {
			t.Fatal("workspace protection mixed", e)
		}
	}
}

type deliveryTickStore struct {
	billing.DeliveryProtectionStore
	read func() time.Time
}

func (s deliveryTickStore) DBNow(context.Context) (time.Time, error) { return s.read(), nil }
func TestExactDeliveryFinalClockAfterCoverageAndReplayWaits(t *testing.T) {
	d := exactDeliveryFixture(t)
	p, e := d.protect(kernel.NewID())
	if e != nil {
		t.Fatal(e)
	}
	for _, replay := range []bool{false, true} {
		e = d.f.transactions.WithWorkspaceTx(context.Background(), d.f.session, d.f.wid, func(tx *sql.Tx) error {
			n := 0
			store := deliveryTickStore{DeliveryProtectionStore: billingstore.New(tx), read: func() time.Time {
				n++
				if n == 1 {
					return d.at
				}
				return p.Deadline
			}}
			if replay {
				_, e := d.f.service.billing.ProtectDeliveryTx(context.Background(), store, d.f.wid, d.ref, d.quote, d.line, kernel.NewID(), d.fact.ProofID, d.fees, d.binding(tx))
				return e
			}
			_, e := d.f.service.billing.DeliveryCoverageTx(context.Background(), store, d.f.wid, d.ref, d.fact.ProofID, d.binding(tx))
			return e
		})
		if !errors.Is(e, kernel.ErrConflict) {
			t.Fatal("expired protection returned after wait", replay, e)
		}
	}
}

func TestExactDeliveryReturnedInitialFactCannotChangeProofForCoverage(t *testing.T) {
	d := exactDeliveryFixture(t)
	p, e := d.protect(kernel.NewID())
	if e != nil {
		t.Fatal(e)
	}
	e = d.within(func(s billing.DeliveryProtectionStore) error {
		_, e := d.f.service.billing.ReconcileDeliveryTx(context.Background(), s, d.f.wid, d.fact.ProofID, d.fees)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	returned := billing.SettlementFact{Kind: "return", Reason: "objective_defect", OriginalActionID: p.OriginalActionID, Credits: 1, PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}
	e = d.within(func(s billing.DeliveryProtectionStore) error {
		_, e := d.f.service.billing.ApplySettlementTx(context.Background(), s, d.f.wid, d.quote, d.line, kernel.NewID(), returned.ProofID, func(context.Context, string, string, string, string) (billing.SettlementFact, error) {
			return returned, nil
		})
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	if err := d.requireFunding(d.ref, d.quote); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("returned settlement authorized delivery", err)
	}
	d.fact.ProofID = kernel.NewID()
	if _, e = d.protect(kernel.NewID()); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("returned artifact regained coverage", e)
	}
}

func deliveryAudit(d deliveryFixture) billing.DeliveryClosureVerifier {
	evidence := billing.DeliveryClosureEvidence{ActorID: d.f.session.UserID, ProofID: kernel.NewID(), PolicyVersion: billing.M1DeliveryProtectionPolicy}
	return func(context.Context, string, billing.PendingDelivery) (billing.DeliveryClosureEvidence, error) {
		return evidence, nil
	}
}
func TestExactDeliveryPendingPrefixAndZeroDifferenceClose(t *testing.T) {
	first := exactDeliveryFixture(t)
	first.fact.Quantity = "0.05"
	p, e := first.protect(kernel.NewID())
	if e != nil || p.Expected.Charged != 1 {
		t.Fatal(p, e)
	}
	next := first
	next.fact.ProofID = kernel.NewID()
	next.fact.LogicalUnitID = kernel.NewID()
	second, e := next.protect(kernel.NewID())
	if e != nil || second.Expected.Charged != 0 || second.Expected.MeteredQuantity != "0.05" {
		t.Fatal(second, e)
	}
	e = next.within(func(s billing.DeliveryProtectionStore) error {
		_, e := next.f.service.billing.ReconcileDeliveryTx(context.Background(), s, next.f.wid, next.fact.ProofID, next.fees)
		return e
	})
	if !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("skipped pending prefix", e)
	}
	first.at = p.Deadline
	next.at = second.Deadline
	e = next.within(func(s billing.DeliveryProtectionStore) error {
		_, e := next.f.service.billing.CloseDeliveryProtectionTx(context.Background(), s, next.f.wid, next.fact.ProofID, kernel.NewID(), deliveryAudit(next))
		return e
	})
	if !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("closed later prefix first", e)
	}
	for _, d := range []deliveryFixture{first, next} {
		e = d.within(func(s billing.DeliveryProtectionStore) error {
			_, e := d.f.service.billing.CloseDeliveryProtectionTx(context.Background(), s, d.f.wid, d.fact.ProofID, kernel.NewID(), deliveryAudit(d))
			return e
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	later := next
	later.fact.ProofID = kernel.NewID()
	later.fact.LogicalUnitID = kernel.NewID()
	later.fact.Quantity = "0.01"
	e = later.within(func(s billing.DeliveryProtectionStore) error {
		r, e := later.f.service.billing.ApplySettlementTx(context.Background(), s, later.f.wid, later.quote, later.line, kernel.NewID(), later.fact.ProofID, later.fees)
		if e == nil && r.Charged != 1 {
			t.Fatal("waiver shifted charge", r)
		}
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	var waived, paid int64
	if e = first.f.db.QueryRow(`SELECT COALESCE(sum(waived_credits),0),COALESCE(sum(charged),0) FROM billing_settlement_actions`).Scan(&waived, &paid); e != nil || waived != 1 || paid != 1 {
		t.Fatal(waived, paid, e)
	}
}
func TestExactDeliveryAuditFailureRollsBackClosureAndKeepsExpiredHold(t *testing.T) {
	d := exactDeliveryFixture(t)
	p, e := d.protect(kernel.NewID())
	if e != nil {
		t.Fatal(e)
	}
	d.at = p.Deadline
	if _, e = d.f.db.Exec(`CREATE FUNCTION fail_delivery_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'fixture audit failure';END $$;CREATE TRIGGER fail_delivery_audit BEFORE INSERT ON billing_delivery_closures FOR EACH ROW EXECUTE FUNCTION fail_delivery_audit()`); e != nil {
		t.Fatal(e)
	}
	e = d.within(func(s billing.DeliveryProtectionStore) error {
		_, e := d.f.service.billing.CloseDeliveryProtectionTx(context.Background(), s, d.f.wid, d.fact.ProofID, kernel.NewID(), deliveryAudit(d))
		return e
	})
	if e == nil {
		t.Fatal("audit failure ignored")
	}
	var state string
	var actions int
	if e = d.f.db.QueryRow(`SELECT state FROM billing_pending_delivery_units WHERE id=$1`, p.ID).Scan(&state); e != nil || state != "pending" {
		t.Fatal(state, e)
	}
	if e = d.f.db.QueryRow(`SELECT count(*) FROM billing_settlement_actions`).Scan(&actions); e != nil || actions != 0 {
		t.Fatal("partial waiver committed", actions, e)
	}
	b, e := d.f.service.billing.GetBalance(context.Background(), d.f.session, d.f.wid)
	if e != nil || b.Available != 80 || b.Reserved != 20 {
		t.Fatal(b, e)
	}
	e = d.f.transactions.WithWorkspaceTx(context.Background(), d.f.session, d.f.wid, func(tx *sql.Tx) error {
		_, e := d.f.service.billing.DeliveryCoverageTx(context.Background(), deliveryTestStore{billingstore.New(tx), d.at}, d.f.wid, d.ref, d.fact.ProofID, d.binding(tx))
		return e
	})
	if !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("expired unclosed hold still authorized", e)
	}
}
func TestExactDeliveryBindingRejectsDifferentFileAndUnavailableVerifier(t *testing.T) {
	d := exactDeliveryFixture(t)
	if _, e := d.protect(kernel.NewID()); e != nil {
		t.Fatal(e)
	}
	file, version := workMetadataFileFixture(t, d.f)
	wrong := d
	wrong.ref.FileID = file
	wrong.ref.FileVersionID = version
	if _, e := wrong.protect(kernel.NewID()); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("same-hash other file authorized", e)
	}
	e := d.within(func(s billing.DeliveryProtectionStore) error {
		_, e := d.f.service.billing.ProtectDeliveryTx(context.Background(), s, d.f.wid, d.ref, d.quote, d.line, kernel.NewID(), d.fact.ProofID, d.fees, nil)
		return e
	})
	if !errors.Is(e, billing.ErrUnavailable) {
		t.Fatal("missing source verifier allowed", e)
	}
	e = d.within(func(s billing.DeliveryProtectionStore) error {
		_, e := d.f.service.billing.DeliveryCoverageTx(context.Background(), s, d.f.wid, d.ref, d.fact.ProofID, nil)
		return e
	})
	if !errors.Is(e, billing.ErrUnavailable) {
		t.Fatal("unverifiable coverage", e)
	}
}
func TestExactDeliveryFinalAuthorizationFailureRollsBackBinding(t *testing.T) {
	d := exactDeliveryFixture(t)
	e := d.f.transactions.WithWorkspaceTx(context.Background(), d.f.session, d.f.wid, func(tx *sql.Tx) error {
		calls := 0
		source := d.binding(tx)
		_, e := d.f.service.billing.ProtectDeliveryTx(context.Background(), deliveryTestStore{billingstore.New(tx), d.at}, d.f.wid, d.ref, d.quote, d.line, kernel.NewID(), d.fact.ProofID, d.fees, func(ctx context.Context, wid string, r billing.DeliveryResource, s billing.DeliverySource) error {
			calls++
			if calls == 2 {
				return kernel.ErrForbidden
			}
			return source(ctx, wid, r, s)
		})
		return e
	})
	if !errors.Is(e, kernel.ErrForbidden) {
		t.Fatal(e)
	}
	for _, table := range []string{"billing_pending_delivery_units", "billing_pending_delivery_allocations", "billing_delivery_resource_bindings", "billing_settlement_action_identities"} {
		var n int
		if e = d.f.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); e != nil || n != 0 {
			t.Fatal("partial binding", table, n, e)
		}
	}
}

func TestExactDeliveryConcurrentProtectAndReleaseShareOneOutcome(t *testing.T) {
	d := exactDeliveryFixture(t)
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); <-start; _, e := d.protect(kernel.NewID()); errs <- e }()
	go func() {
		defer wg.Done()
		<-start
		f := billing.SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: billing.M1SettlementPolicy, ProofID: kernel.NewID()}
		errs <- d.within(func(s billing.DeliveryProtectionStore) error {
			_, e := d.f.service.billing.ApplySettlementTx(context.Background(), s, d.f.wid, d.quote, d.line, kernel.NewID(), f.ProofID, func(context.Context, string, string, string, string) (billing.SettlementFact, error) { return f, nil })
			return e
		})
	}()
	close(start)
	wg.Wait()
	close(errs)
	ok, rejected := 0, 0
	for e := range errs {
		if e == nil {
			ok++
		} else if errors.Is(e, kernel.ErrConflict) {
			rejected++
		} else {
			t.Fatal(e)
		}
	}
	if ok != 1 || rejected != 1 {
		t.Fatal("race accepted both effects", ok, rejected)
	}
	var protection int
	if e := d.f.db.QueryRow(`SELECT count(*) FROM billing_pending_delivery_units`).Scan(&protection); e != nil {
		t.Fatal(e)
	}
	b, e := d.f.service.billing.GetBalance(context.Background(), d.f.session, d.f.wid)
	if e != nil {
		t.Fatal(e)
	}
	if protection == 1 {
		if b.Available != 80 || b.Reserved != 20 {
			t.Fatal(b)
		}
	} else if b.Available != 90 || b.Reserved != 10 {
		t.Fatal(b)
	}
}
func TestExactDeliveryConcurrentRefundFreezePreservesOriginalCoverage(t *testing.T) {
	d := exactDeliveryFixture(t)
	ctx := context.Background()
	start := make(chan struct{})
	errs := make(chan error, 2)
	go func() {
		<-start
		_, err := d.protect(kernel.NewID())
		errs <- err
	}()
	go func() {
		<-start
		errs <- d.f.service.billing.ReserveRefund(ctx, d.f.session, d.f.wid, "synthetic-refund-freeze", 10)
	}()
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if err := d.requireFunding(d.ref, d.quote); err != nil {
		t.Fatal("simulated refund freeze displaced original delivery coverage", err)
	}
	b, err := d.f.service.billing.GetBalance(ctx, d.f.session, d.f.wid)
	if err != nil || b.Available != 70 || b.Reserved != 20 || b.RefundReserved != 10 {
		t.Fatalf("concurrent funding changed source conservation: %+v, %v", b, err)
	}
	if err := d.f.service.billing.ReleaseRefund(ctx, d.f.session, d.f.wid, "synthetic-refund-freeze", 10); err != nil {
		t.Fatal(err)
	}
	if err := d.requireFunding(d.ref, d.quote); err != nil {
		t.Fatal("refund release also changed delivery coverage", err)
	}
}

func TestExactDeliveryConcurrentProofProtectsAllocationsOnce(t *testing.T) {
	d := exactDeliveryFixture(t)
	type result struct {
		p billing.PendingDelivery
		e error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; p, e := d.protect(kernel.NewID()); results <- result{p, e} }()
	}
	close(start)
	wg.Wait()
	close(results)
	id := ""
	for r := range results {
		if r.e != nil {
			t.Fatal(r.e)
		}
		if id != "" && id != r.p.ID {
			t.Fatal("duplicate protection identity")
		}
		id = r.p.ID
	}
	var count int
	var amount int64
	if e := d.f.db.QueryRow(`SELECT count(DISTINCT p.id),COALESCE(sum(a.amount),0) FROM billing_pending_delivery_units p LEFT JOIN billing_pending_delivery_allocations a ON a.protection_id=p.id`).Scan(&count, &amount); e != nil || count != 1 || amount != 10 {
		t.Fatal(count, amount, e)
	}
}
func TestExactDeliveryDatabaseRejectsAConservedButProtectedRelease(t *testing.T) {
	d := exactDeliveryFixture(t)
	p, e := d.protect(kernel.NewID())
	if e != nil {
		t.Fatal(e)
	}
	tx, e := d.f.db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	s := billingstore.New(tx)
	ctx := context.Background()
	if e = s.LockWallet(ctx, d.f.wid); e != nil {
		t.Fatal(e)
	}
	rows, e := s.ReadAllocations(ctx, p.ReservationID)
	if e != nil || len(rows) != 1 {
		t.Fatal(rows, e)
	}
	a := rows[0]
	if e = s.ChangeAllocation(ctx, a.ID, 0, 11, "partially_settled"); e != nil {
		t.Fatal(e)
	}
	if e = s.ChangeLotAvailable(ctx, a.LotID, 11); e != nil {
		t.Fatal(e)
	}
	event := billing.LedgerEvent{Kind: "generation_release", Amount: 11, AvailableDelta: 11, ReservedDelta: -11}
	if e = s.AppendSettlementLedger(ctx, d.f.wid, billing.LedgerWrite{ID: kernel.NewID(), Key: "fixture-bypass-release", ReservationID: p.ReservationID, Event: event, At: d.at}, []billing.SettlementPosting{{AllocationID: a.ID, LotID: a.LotID, Amount: 11}}); e != nil {
		t.Fatal(e)
	}
	if e = s.ChangeWallet(ctx, d.f.wid, event); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e == nil || !strings.Contains(e.Error(), "BILLING_PROTECTED_ALLOCATION_RELEASED") {
		t.Fatal("protected allocation bypass", e)
	}
	b, e := d.f.service.billing.GetBalance(ctx, d.f.session, d.f.wid)
	if e != nil || b.Available != 80 || b.Reserved != 20 {
		t.Fatal(b, e)
	}
}
func TestExactDeliveryCannotBorrowAnotherReservation(t *testing.T) {
	d := exactDeliveryFixture(t)
	ctx := context.Background()
	if e := d.f.service.billing.Release(ctx, d.f.session, d.f.wid, "quote:"+d.quote, 20); e != nil {
		t.Fatal(e)
	}
	if e := d.f.service.billing.Reserve(ctx, d.f.session, d.f.wid, "other-reservation", 20); e != nil {
		t.Fatal(e)
	}
	if _, e := d.protect(kernel.NewID()); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("borrowed unrelated reservation", e)
	}
}
