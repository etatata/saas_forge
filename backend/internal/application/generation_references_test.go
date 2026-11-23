package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/assets/readmodel/mentions"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func TestM1ReferencePolicyPinsNoReferenceRequestAndPersistsNoPrivateBody(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	calls := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) { calls++; return m1ScriptResponse(t), nil })}
	h, _, input := m1ScriptHandler(t, f, cfg)
	if _, e := h.Execute(context.Background(), input); e != nil {
		t.Fatal(e)
	}
	var rule, digest, bindings string
	if e := f.db.QueryRow(`SELECT reference_rule,reference_digest,reference_bindings::text FROM ai_attempts`).Scan(&rule, &digest, &bindings); e != nil || rule != "reference-binding-v1" || len(digest) != 64 || bindings != "[]" || calls != 1 {
		t.Fatal("missing explicit empty binding", rule, digest, bindings, calls, e)
	}
	if _, e := f.db.Exec(`UPDATE ai_attempts SET reference_digest=$1`, strings.Repeat("a", 64)); e == nil {
		t.Fatal("original reference proof was mutable")
	}
	if _, e := f.db.Exec(`INSERT INTO ai_attempts SELECT * FROM ai_attempts`); e == nil {
		t.Fatal("attempt identity duplicated")
	}
}

func TestM1FrameMediaPreservesActualPNGOrJPEGFormatAndExactBytes(t *testing.T) {
	for _, format := range []string{"png", "jpeg"} {
		t.Run(format, func(t *testing.T) {
			var raw bytes.Buffer
			img := image.NewRGBA(image.Rect(0, 0, 2, 2))
			var e error
			if format == "png" {
				e = png.Encode(&raw, img)
			} else {
				e = jpeg.Encode(&raw, img, nil)
			}
			if e != nil {
				t.Fatal(e)
			}
			s := m1GenerationScope{references: &ai.ReferencePolicy{Bindings: []ai.ReferenceBinding{{Role: "first_frame", VersionID: "22222222-2222-4222-8222-222222222222", Digest: ai.RequestPromptDigest(raw.String())}}}}
			refs, e := m1FrameMedia(s, raw.Bytes())
			if e != nil || len(refs) != 1 || !strings.HasPrefix(refs[0].URL, "data:image/"+format+";base64,") {
				t.Fatal("encoded reference lied about its actual format", format, e)
			}
		})
	}
}

func TestM1ReferenceRejectsVisualProfileOrExpiredLicenseBeforeFirstHTTP(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(map[bool]string{false: "visual-unsupported", true: "expired"}[expired], func(t *testing.T) {
			f, admitted, cfg := m1GenerationFixtureWithInput(t, func(f admissionFixture, c *creation.InputContent) {
				file, version, profile, pv := kernel.NewID(), kernel.NewID(), kernel.NewID(), kernel.NewID()
				if _, e := f.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic-reference.png',clock_timestamp())`, file, f.wid, f.session.UserID); e != nil {
					t.Fatal(e)
				}
				if _, e := f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,'ready',$4,64,'{"kind":"image","contentType":"image/png","width":64,"height":64,"streams":1}','dev-media-v1',clock_timestamp())`, version, f.wid, file, strings.Repeat("c", 64)); e != nil {
					t.Fatal(e)
				}
				if _, e := f.db.Exec(`INSERT INTO asset_profiles(id,workspace_id,created_by,kind,name,current_revision) VALUES($1,$2,$3,'product','杯',0)`, profile, f.wid, f.session.UserID); e != nil {
					t.Fatal(e)
				}
				if _, e := f.db.Exec(`INSERT INTO asset_profile_versions(id,workspace_id,profile_id,revision,data,schema_version) VALUES($1,$2,$3,1,'{"name":"杯","description":"白色陶瓷"}',2)`, pv, f.wid, profile); e != nil {
					t.Fatal(e)
				}
				if _, e := f.db.Exec(`INSERT INTO asset_profile_files(workspace_id,profile_version_id,file_version_id,role,position) VALUES($1,$2,$3,'image',0)`, f.wid, pv, version); e != nil {
					t.Fatal(e)
				}
				if _, e := f.db.Exec(`UPDATE asset_profiles SET current_revision=1 WHERE id=$1`, profile); e != nil {
					t.Fatal(e)
				}
				objects, e := filevault.NewLocalStore(filepath.Join(t.TempDir(), "objects"))
				if e != nil {
					t.Fatal(e)
				}
				f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), objects, m1TestValidator{}, f.now)
				if _, e := f.service.assets.CreateLicense(context.Background(), f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: version, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: time.Now().Add(48 * time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-reference-only"}); e != nil {
					t.Fatal(e)
				}
				c.Mentions = []creation.InputMention{{Kind: "product", ID: profile, VersionID: pv}}
			})
			calls := 0
			cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { calls++; return m1ScriptResponse(t), nil })}
			if expired {
				cfg.Clock = func() time.Time { return time.Now().Add(72 * time.Hour) }
			}
			h, _, input := m1ScriptHandler(t, f, cfg)
			result, e := h.Execute(context.Background(), input)
			if calls != 0 {
				t.Fatal("unsupported or unlicensed source was sent", calls, e)
			}
			if !expired && !errors.Is(e, creation.ErrReferenceUnsupported) {
				t.Fatal("visual rejection did not reach the reference gate", e)
			}
			if expired {
				if e != nil || result.Deferral == nil {
					t.Fatal("expired authorization must suspend the registered stage", result, e)
				}
				g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
				if e != nil {
					t.Fatal(e)
				}
				_, e = g.prepare(context.Background(), input, "script")
				var blocked *assets.LicenseBlockedError
				if !errors.Is(e, errM1GenerationSuspended) || !errors.As(e, &blocked) {
					t.Fatal("license cause lost while suspending", e)
				}
				f.service.now = cfg.Clock
				view, err := f.service.ReadMarketingStagePreview(context.Background(), f.session, f.wid, f.project, admitted.VideoTaskID)
				if !errors.As(err, &blocked) || view.VideoTaskID != "" || view.Script != nil || len(view.Keyframes) != 0 {
					t.Fatalf("expired original request license allowed stage metadata: %+v, %v", view, err)
				}
			}

			var attempts, reservations int
			if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM ai_execution_reservations)`).Scan(&attempts, &reservations); e != nil || attempts != 0 || reservations != 0 {
				t.Fatal("rejected reference gained execution/cost facts", attempts, reservations, e)
			}
		})
	}
}

func TestM1ReferenceLegacyOrUnknownPreparedRuleCannotPost(t *testing.T) {
	for _, rule := range []string{"", "reference-binding-future"} {
		t.Run(rule, func(t *testing.T) {
			f, _, cfg := m1GenerationFixture(t)
			calls := 0
			cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { calls++; return m1ScriptResponse(t), nil })}
			h, backend, input := m1ScriptHandler(t, f, cfg)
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
				if e = m1CompileScope(&s, creation.ShotCompilerV1); e != nil {
					return e
				}
				if e = g.bindExecutionConstraints(ctx, tx, &s, false); e != nil {
					return e
				}
				m := s.attempt.Metadata
				m.InputDigest = strings.Repeat("f", 64)
				m.CompilationRule = creation.ShotCompilerV1
				m.CompilationDigest = s.compilationDigest
				if rule == "" {
					m.ReferenceRule = ""
					m.ReferenceDigest = ""
					m.ReferenceScopeDigest = ""
					m.ReferenceBindings = ""
				} else {
					m.ReferenceRule = rule
					p, _, e := ai.ReferencePolicyFromMetadata(s.attempt.Metadata)
					if e != nil {
						return e
					}
					p.Rule = rule
					m.ReferenceDigest = ai.ReferencePolicyDigest(p)
				}
				_, e = ai.PrepareAttemptTx(ctx, aistore.New(tx), ai.AttemptInput{WorkspaceID: input.Job.WorkspaceID, RunID: input.Job.RunID, JobID: input.Job.JobID, UnitID: s.budget.BaseUnitID, Number: 1, Selection: s.attempt.Selection, Metadata: m}, f.now())
				return e
			})
			if e != nil {
				t.Fatal(e)
			}
			for n := 0; n < 2; n++ {
				if _, e = h.Execute(context.Background(), input); e == nil || calls != 0 {
					t.Fatal("unknown binding rule was replaced", e, calls)
				}
			}
			// Already observed legacy output recovers unchanged, but cannot
			// supply a new reference rule to the next stage of this run.
			e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
				s, e := g.gates(ctx, tx, input)
				if e != nil {
					return e
				}
				store := aistore.New(tx)
				a, found, e := store.FindAttempt(ctx, input.Job.WorkspaceID, input.Job.JobID, 1)
				if e != nil {
					return e
				}
				if !found {
					return kernel.ErrConflict
				}
				if _, e = ai.RecordExternalIdentityTx(ctx, store, a.WorkspaceID, a.ID, "synthetic-legacy-script", f.now()); e != nil {
					return e
				}
				if e = ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: a.WorkspaceID, AttemptID: a.ID, State: "succeeded", ExternalID: "synthetic-legacy-script", RequestID: "synthetic-legacy-script", ObservedAt: f.now()}); e != nil {
					return e
				}
				doc := m1ScriptTemplate(s.plan, *s.input.Request.LicenseRegion)
				digest, e := creation.ValidateStoryboardContent(doc)
				if e != nil {
					return e
				}
				_, e = creation.StageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), creation.StageOutput{ID: kernel.NewID(), WorkspaceID: a.WorkspaceID, ProjectID: input.Command.ProjectID, TaskID: input.Job.VideoTaskID, RequestID: input.Job.RequestID, RunID: a.RunID, JobID: a.JobID, AttemptID: a.ID, CreatorID: s.creator, Kind: "script", ItemKey: "script", InputDigest: a.Metadata.InputDigest, Digest: digest, Content: &doc, CreatedAt: f.now()})
				return e
			})
			if e != nil {
				t.Fatal(e)
			}
			result, e := h.Execute(context.Background(), input)
			if e != nil || calls != 0 {
				t.Fatal("legacy output lost", e, calls)
			}
			if e = backend.Complete(context.Background(), input.Job, kernel.NewID(), result); e != nil {
				t.Fatal(e)
			}
			var frame WorkflowStageHandler
			for _, candidate := range g.handlers() {
				if candidate.Route.Kind == "keyframe" {
					frame = candidate
				}
			}
			job, found, e := backend.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{frame.Route}, time.Minute)
			if e != nil || !found {
				t.Fatal(e, found)
			}
			next, e := backend.Load(context.Background(), job)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = frame.Execute(context.Background(), next); e == nil || calls != 0 {
				t.Fatal("next stage invented a rule for legacy run", e, calls)
			}
		})
	}
}

func TestM1ReferenceFactsUseOriginalVersionAfterCurrentProfileEdit(t *testing.T) {
	const name = "杯子"
	const original = "原版白色陶瓷"
	const newer = "新版透明玻璃"
	var profile, version string
	f, _, cfg := m1GenerationFixtureWithInput(t, func(f admissionFixture, c *creation.InputContent) {
		profile, version = kernel.NewID(), kernel.NewID()
		if _, e := f.db.Exec(`INSERT INTO asset_profiles(id,workspace_id,created_by,kind,name,current_revision) VALUES($1,$2,$4,'product',$3,1)`, profile, f.wid, name, f.session.UserID); e != nil {
			t.Fatal(e)
		}
		data, _ := json.Marshal(map[string]string{"name": name, "description": original})
		if _, e := f.db.Exec(`INSERT INTO asset_profile_versions(id,workspace_id,profile_id,revision,data,schema_version) VALUES($1,$2,$3,1,$4,2)`, version, f.wid, profile, data); e != nil {
			t.Fatal(e)
		}
		c.Mentions = []creation.InputMention{{Kind: "product", ID: profile, VersionID: version}}
	})
	next := kernel.NewID()
	data, _ := json.Marshal(map[string]string{"name": name, "description": newer})
	if _, e := f.db.Exec(`INSERT INTO asset_profile_versions(id,workspace_id,profile_id,revision,data,schema_version) VALUES($1,$2,$3,2,$4,2)`, next, f.wid, profile, data); e != nil {
		t.Fatal(e)
	}
	if _, e := f.db.Exec(`UPDATE asset_profiles SET current_revision=2,name='同名当前头' WHERE id=$1`, profile); e != nil {
		t.Fatal(e)
	}
	if e := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		reader := generationReferenceReader{assetmerchant.New(tx, creationstore.Projects(tx, f.creation)), mentions.New(tx)}
		_, e := assets.ResolveGenerationReference(context.Background(), reader, kernel.NewID(), "product", profile, version)
		if !errors.Is(e, kernel.ErrNotFound) {
			t.Fatal("exact source escaped its workspace", e)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	calls := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), original) || strings.Contains(string(raw), newer) || strings.Contains(string(raw), "同名当前头") {
			t.Error("request used current profile or lost adopted facts")
		}
		// A second current-head edit occurs while the exact request is in
		// flight. It cannot change this attempt's input/source provenance.
		third := kernel.NewID()
		if _, e := f.db.Exec(`INSERT INTO asset_profile_versions(id,workspace_id,profile_id,revision,data,schema_version) VALUES($1,$2,$3,3,'{"name":"杯子","description":"在途修改后的黑色杯"}',2)`, third, f.wid, profile); e != nil {
			t.Fatal(e)
		}
		if _, e := f.db.Exec(`UPDATE asset_profiles SET current_revision=3 WHERE id=$1`, profile); e != nil {
			t.Fatal(e)
		}
		return m1ScriptResponse(t), nil
	})}
	h, _, input := m1ScriptHandler(t, f, cfg)
	if _, e := h.Execute(context.Background(), input); e != nil {
		t.Fatal(e)
	}
	var bindings string
	if e := f.db.QueryRow(`SELECT reference_bindings::text FROM ai_attempts`).Scan(&bindings); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(bindings, version) || strings.Contains(bindings, original) || strings.Contains(bindings, name) || calls != 1 {
		t.Fatal("unsafe or unpinned source provenance", bindings, calls)
	}
}

func TestM1ReferenceUnreadyAttachmentCannotCreateInputOrDispatch(t *testing.T) {
	f := admissionFixtureFor(t)
	file, version := kernel.NewID(), kernel.NewID()
	if _, e := f.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'pending-reference.png',clock_timestamp())`, file, f.wid, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,policy_version,created_at) VALUES($1,$2,$3,'pending','dev-media-v1',clock_timestamp())`, version, f.wid, file); e != nil {
		t.Fatal(e)
	}
	_, e := f.creation.SaveInput(context.Background(), f.session, f.wid, "pending-reference", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "原始正文保留", Attachments: []creation.InputAttachment{{ID: "pending", Name: "pending-reference.png", FileVersionID: &version}}, Mentions: []creation.InputMention{}, Preferences: map[string]json.RawMessage{}}})
	if e == nil {
		t.Fatal("unready attachment accepted")
	}
	var jobs, attempts int
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_jobs),(SELECT count(*) FROM ai_attempts)`).Scan(&jobs, &attempts); e != nil || jobs != 0 || attempts != 0 {
		t.Fatal("unready reference dispatched", jobs, attempts, e)
	}
}

func TestM1ReferenceResultCannotPublishAfterFenceIsSuperseded(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	calls := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { calls++; return m1ScriptResponse(t), nil })}
	// Leave time to materialize the original result before exercising expiry.
	h, backend, input := m1ScriptHandler(t, f, cfg, 8*time.Second)
	result, e := h.Execute(context.Background(), input)
	if e != nil {
		t.Fatal(e)
	}
	expiry, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	waitLeaseExpiry(t, expiry, f.db, input.Job.LeaseUntil)
	next, found, e := backend.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{h.Route}, time.Minute)
	if e != nil || !found || next.Fence <= input.Job.Fence {
		t.Fatal("lease takeover failed", e, found)
	}
	if e = backend.Complete(context.Background(), input.Job, kernel.NewID(), result); e == nil {
		t.Fatal("expired reference-bearing result published")
	}
	var publications int
	if e = f.db.QueryRow(`SELECT count(*) FROM creation_stage_publications`).Scan(&publications); e != nil || publications != 0 || calls != 1 {
		t.Fatal("lost lease published or regenerated", publications, calls, e)
	}
	resumed, e := backend.Load(context.Background(), next)
	if e != nil {
		t.Fatal(e)
	}
	cached, e := h.Execute(context.Background(), resumed)
	if e != nil || calls != 1 {
		t.Fatal("new owner did not reuse original output", e, calls)
	}
	if e = backend.Complete(context.Background(), next, kernel.NewID(), cached); e != nil {
		t.Fatal("new owner failed to publish original output", e)
	}

}

func TestM1ReferenceDatabaseRejectsPrivateFieldsAndWrongOrder(t *testing.T) {
	f := admissionFixtureFor(t)
	safe := `[{"position":0,"kind":"file","entityId":"11111111-1111-4111-8111-111111111111","versionId":"22222222-2222-4222-8222-222222222222","fileVersionId":"22222222-2222-4222-8222-222222222222","mediaKind":"image","role":"first_frame","purpose":"marketing","region":"CN","digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]`
	for _, tc := range []struct {
		body    string
		allowed bool
	}{{safe, true}, {strings.Replace(safe, `"position":0`, `"position":1`, 1), false}, {strings.Replace(safe, `"role":"first_frame"`, `"role":"first_frame","prompt":"private"`, 1), false}, {strings.Replace(safe, `"role":"first_frame"`, `"role":"first_frame","url":"https://secret.test/signed"`, 1), false}} {
		var allowed bool
		if e := f.db.QueryRow(`SELECT ai_safe_reference_bindings($1::jsonb)`, tc.body).Scan(&allowed); e != nil || allowed != tc.allowed {
			t.Fatal("safe provenance whitelist failed", allowed, tc.allowed, e)
		}
	}
}
