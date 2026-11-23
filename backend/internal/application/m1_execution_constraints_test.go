package application

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"testing"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/kernel"
)

// These exercise the real SQL/HTTP boundary: replacing an original version
// with the current head, or treating disable as an emergency, breaks them.
func TestM1ExecutionSnapshotKeepsOriginalScopeAndOrdinaryDisable(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { return m1ScriptResponse(t), nil })}
	_, _, input := m1ScriptHandler(t, f, cfg)
	g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	first, e := g.prepare(context.Background(), input, "script")
	if e != nil {
		t.Fatal(e)
	}
	if first.policy == nil || first.attempt.Metadata.ExecutionVerificationID == "" || first.attempt.Metadata.ExecutionConstraintsDigest == "" {
		t.Fatal("missing immutable constraint proof")
	}
	if _, e = f.db.Exec(`UPDATE ai_attempts SET execution_constraints_digest=$1 WHERE id=$2`, strings.Repeat("b", 64), first.attempt.ID); e == nil {
		t.Fatal("constraint proof was mutable")
	}
	// A wider newly published capability must not replace this confirmation.
	next := kernel.NewID()
	_, e = f.db.Exec(`INSERT INTO platform_capability_versions(id,capability_id,version,name,spec,state,created_by,created_at) SELECT $1,capability_id,version+1,name,jsonb_set(spec,'{execution,promptBytes,max}','65536'), 'draft',created_by,created_at FROM platform_capability_versions WHERE id=$2`, next, first.attempt.Selection.CapabilityVersionID)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.db.Exec(`UPDATE platform_capability_versions SET state='published',published_by=created_by,published_at=now() WHERE id=$1`, next)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.db.Exec(`UPDATE platform_capabilities SET latest_version=latest_version+1,published_version_id=$1,status='disabled' WHERE id=$2`, next, first.attempt.Selection.CapabilityID)
	if e != nil {
		t.Fatal(e)
	}
	again, e := g.prepare(context.Background(), input, "script")
	if e != nil || again.attempt != first.attempt || again.policy == nil || *again.policy != *first.policy {
		t.Fatal("original confirmed scope changed", e)
	}
	if _, e = g.script(context.Background(), input); e != nil {
		t.Fatal("ordinary disable cancelled confirmed request", e)
	}
}

func TestM1ExecutionEmergencyAndUnknownRejectBeforeHTTP(t *testing.T) {
	for _, kind := range []string{"emergency", "unknown"} {
		t.Run(kind, func(t *testing.T) {
			f, _, cfg := m1GenerationFixture(t)
			calls := 0
			cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { calls++; return m1ScriptResponse(t), nil })}
			h, _, input := m1ScriptHandler(t, f, cfg)
			if kind == "emergency" {
				if _, e := f.db.Exec(`UPDATE platform_capabilities SET status='emergency_stopped' WHERE code='script.generate'`); e != nil {
					t.Fatal(e)
				}
			} else {
				if _, e := f.db.Exec(`UPDATE platform_tier_releases SET state='draft',published_by=NULL,published_at=NULL WHERE capability_id=(SELECT id FROM platform_capabilities WHERE code='script.generate')`); e == nil {
					t.Fatal("published release was mutable")
				}
				// A separate older catalog chain has no verified release, even though it
				// has published model rows. Reading it must not invent a permit.
				if e := gReadMissingProof(f); !errors.Is(e, catalog.ErrExecutionUnknown) {
					t.Fatal(e)
				}
				return
			}
			if _, e := h.Execute(context.Background(), input); !errors.Is(e, catalog.ErrExecutionStopped) {
				t.Fatal(e)
			}
			if calls != 0 {
				t.Fatal("rejected request reached provider", calls)
			}
		})
	}
}
func gReadMissingProof(f admissionFixture) error {
	actor, e := catalogtest.Admin(context.Background(), f.db, "unverified-constraints@example.test")
	if e != nil {
		return e
	}
	ids, e := catalogtest.Publish(context.Background(), f.db, actor, catalogtest.Chain{Capability: "image.unverified", CapabilitySpec: catalogtest.ExecutionSpec("image.generate"), TierSpec: []byte(`{"width":928,"height":1664}`), CapabilityPublished: true, Route: true, Price: true})
	if e != nil {
		return e
	}
	return f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		_, e := catalogreadmodel.New(tx).ReadExecutionSource(context.Background(), ids.CapabilityVersionID, ids.TierVersionID, "bailian", "bailian-m1-cn-beijing", "cn-beijing")
		return e
	})
}

func TestM1ExecutionUnprovenPreparedAttemptCannotAcquireNewConstraints(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	calls := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { calls++; return m1ScriptResponse(t), nil })}
	h, _, input := m1ScriptHandler(t, f, cfg)
	g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		s, e := g.gates(ctx, tx, input)
		if e != nil {
			return e
		}
		s.line, e = m1StageLine(s.budget.Lines, "script.generate")
		if e != nil {
			return e
		}
		if e = m1CompileScope(&s, "shot-compiler-v1"); e != nil {
			return e
		}
		source, e := catalogreadmodel.New(tx).ReadExecutionSource(ctx, s.line.CapabilityVersionID, s.line.TierVersionID, cfg.Budget.Provider, cfg.Budget.AccountRef, cfg.Budget.Region)
		if e != nil {
			return e
		}
		_, e = ai.PrepareAttemptTx(ctx, aistore.New(tx), ai.AttemptInput{WorkspaceID: input.Job.WorkspaceID, JobID: input.Job.JobID, RunID: input.Job.RunID, UnitID: s.budget.BaseUnitID, Number: 1, Selection: ai.AttemptSelection(source.Selection), Metadata: ai.AttemptMetadata{CompilationRule: "shot-compiler-v1", CompilationDigest: s.compilationDigest}}, f.now())
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = h.Execute(context.Background(), input); !errors.Is(e, catalog.ErrExecutionUnknown) || calls != 0 {
		t.Fatal("legacy prepared request silently gained a new policy", e, calls)
	}
	var held int
	if e = f.db.QueryRow(`SELECT count(*) FROM ai_execution_reservations`).Scan(&held); e != nil || held != 0 {
		t.Fatal("rejected request reserved supplier cost", held, e)
	}
}

func TestM1ExecutionAcceptsOriginalRouteVersionProofAndRejectsUnrelatedProof(t *testing.T) {
	for _, related := range []bool{true, false} {
		t.Run(map[bool]string{true: "original-version", false: "unrelated-version"}[related], func(t *testing.T) {
			f := admissionFixtureFor(t)
			ctx := context.Background()
			actor, e := catalogtest.Admin(ctx, f.db, "route-constraint-proof@example.test")
			if e != nil {
				t.Fatal(e)
			}
			ids, e := catalogtest.Publish(ctx, f.db, actor, catalogtest.Chain{Capability: "image.generate", CapabilitySpec: catalogtest.ExecutionSpec("image.generate"), TierSpec: []byte(`{"width":928,"height":1664}`), Model: "qwen-image-2.0-2026-03-03", CapabilityPublished: true, Route: true, Price: true})
			if e != nil {
				t.Fatal(e)
			}
			target := ids.RouteVersionID
			if !related {
				target = kernel.NewID()
			}
			if e = catalogtest.VerifyExecution(ctx, f.db, actor, ids, "route", target); e != nil {
				t.Fatal(e)
			}
			e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
				source, e := catalogreadmodel.New(tx).ReadExecutionSource(ctx, ids.CapabilityVersionID, ids.TierVersionID, "bailian", "bailian-m1-cn-beijing", "cn-beijing")
				if e != nil {
					return e
				}
				snap, e := catalog.ResolveExecutionSnapshot(source)
				if e != nil {
					return e
				}
				if snap.Selection.RouteVersionID != ids.RouteVersionID || snap.VerificationID == "" {
					t.Fatal("missing exact route proof")
				}
				return nil
			})
			if related && e != nil || !related && !errors.Is(e, catalog.ErrExecutionUnknown) {
				t.Fatal("route proof identity not respected", e)
			}
		})
	}
}

func TestM1ExecutionAutomaticallySelectedSkillEmergencyRejectsBeforeHTTP(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	calls := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { calls++; return m1ScriptResponse(t), nil })}
	h, _, input := m1ScriptHandler(t, f, cfg)
	if _, e := f.db.Exec(`UPDATE platform_skills SET status='emergency_stopped' WHERE id=$1`, f.skillID); e != nil {
		t.Fatal(e)
	}
	if _, e := h.Execute(context.Background(), input); e == nil || calls != 0 {
		t.Fatal("automatic skill emergency was ignored", e, calls)
	}
}

func TestM1ExecutionOriginalPriceDisableAllowsAndEmergencyStopsBeforeHTTP(t *testing.T) {
	for _, status := range []string{"disabled", "emergency_stopped"} {
		t.Run(status, func(t *testing.T) {
			f, _, cfg := m1GenerationFixture(t)
			calls := 0
			cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { calls++; return m1ScriptResponse(t), nil })}
			h, _, input := m1ScriptHandler(t, f, cfg)
			if _, e := f.db.Exec(`UPDATE platform_tier_prices p SET status=$1 FROM platform_capability_tiers t JOIN platform_capabilities c ON c.id=t.capability_id WHERE p.tier_id=t.id AND c.code='script.generate'`, status); e != nil {
				t.Fatal(e)
			}
			_, e := h.Execute(context.Background(), input)
			if status == "disabled" {
				if e != nil || calls != 1 {
					t.Fatal("ordinary disable cancelled original price", calls, e)
				}
			} else if e == nil || calls != 0 {
				t.Fatal("original price emergency ignored", calls, e)
			}
		})
	}
}
