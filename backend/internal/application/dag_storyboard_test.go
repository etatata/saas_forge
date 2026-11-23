package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func failedStoryboardDAGFixture(t *testing.T, withCheckpoint bool, videoUnit ...string) (admissionFixture, workflow.DAG) {
	t.Helper()
	unit := ""
	if len(videoUnit) != 0 {
		unit = videoUnit[0]
	}
	f, req, admitted, _ := confirmationFixtureWithVideoUnit(t, unit)
	ctx := context.Background()
	parameters, err := platformconfigstore.NewService(f.transactions, f.now)
	if err != nil {
		t.Fatal(err)
	}
	f.service.parameters = parameters
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "story-dag", 1000); err != nil {
		t.Fatal(err)
	}
	req.ID = "story-dag-total"
	req.Quantity = "3"
	if withCheckpoint {
		actor, err := catalogtest.Admin(ctx, f.db, "wait-recovery-second-line@example.test")
		if err != nil {
			t.Fatal(err)
		}
		image, err := catalogtest.Publish(ctx, f.db, actor, catalogtest.Chain{Capability: "image.generate", CapabilitySpec: catalogtest.ExecutionSpec("image.generate"), CapabilityPublished: true, Route: true, Price: true, Unit: "image"})
		if err != nil {
			t.Fatal(err)
		}
		quantity := "9"
		if unit == "shot" {
			quantity = "3"
		}
		req.Lines = []QuoteLineRequest{{Key: "video", TierID: req.TierID, Quantity: quantity}, {Key: "keyframe", TierID: image.TierID, Quantity: "2"}}
		req.TierID, req.Quantity = "", ""
	}
	req.Scope = json.RawMessage(`{"kind":"marketing_total"}`)
	if _, err := f.service.CreateQuote(ctx, f.session, req); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "story-dag"); err != nil {
		t.Fatal(err)
	}
	leases := workflowstore.NewLeases(f.transactions)
	root, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	if _, err := leases.Complete(ctx, root.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	// The storyboard command freezes revision 1 even though the budget's
	// original run remains at project revision 0.
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		return creationstore.Projects(tx, f.creation).AdoptProject(ctx, f.wid, f.project, func(int64) (bool, error) { return true, nil })
	}); err != nil {
		t.Fatal(err)
	}
	content := storyboardContent()
	storyboards := f.creation
	if withCheckpoint {
		objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "private"))
		if err != nil {
			t.Fatal(err)
		}
		f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), objects, filevault.DockerValidator{Image: "synthetic-unused-validator"}, f.now)
		refs := f.service.admissionReferences
		refs.DocumentDependencies = StoryboardDependencies(f.service.assets, f.creation)
		storyboards = creationstore.NewService(f.transactions, f.now, refs)
		file, version := identity.NewID(), identity.NewID()
		if _, err := f.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic recovery frame',clock_timestamp())`, file, f.wid, f.session.UserID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at)
 VALUES($1,$2,$3,'ready',$4,64,'{"kind":"image","contentType":"image/png","width":64,"height":64,"streams":1}','dev-media-v1',clock_timestamp())`, version, f.wid, file, strings.Repeat("c", 64)); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: version, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:task-wait-recovery-frame"}); err != nil {
			t.Fatal(err)
		}
		content.Shots[0].KeyframeVersionID = &version
		next := content.Shots[0]
		next.ID, next.StartMs, next.EndMs = "shot-b", "3000", "6000"
		content.Shots = append(content.Shots, next)
		content.DurationMs = "6000"
	}
	doc, err := storyboards.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "1", Content: content})
	if err != nil {
		t.Fatal("save storyboard fixture", err)
	}
	if withCheckpoint {
		check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, doc.ProjectRevision)
		if err != nil {
			t.Fatal("check fixture license", err)
		}
		if _, err := f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, doc.ProjectRevision); err != nil {
			t.Fatal("confirm fixture license check", err)
		}
	}
	doc, err = storyboards.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: "1", Key: "story-dag-production"}); err != nil {
		t.Fatal(err)
	}
	j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "storyboard_production"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	var g workflow.DAG
	h := strings.Repeat("a", 64)
	plan := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "render", Kind: "local_fixture", InputDigest: h, SpecDigest: h}}}
	claim := func() workflow.LeasedJob { return claimDAGNode(t, leases) }
	if withCheckpoint {
		budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
		if err != nil {
			t.Fatal(err)
		}
		plan, err = m1FrozenProductionPlan(doc, budget.Lines)
		if err != nil {
			t.Fatal(err)
		}
		claim = func() workflow.LeasedJob {
			job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, 30*time.Second)
			if err != nil || !found {
				t.Fatal("video fixture was not claimable", err)
			}
			return job
		}
	}
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		store := workflowstore.New(tx)
		_, err := workflow.CompleteJobTx(ctx, store, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			var err error
			g, err = workflow.InstallDAGTx(ctx, store, r, plan)
			return err
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if g.Scope.ProjectRevision != 1 || g.Scope.CommandKind != "storyboard_production" || g.Scope.CommandDigest != doc.Digest {
		t.Fatal("DAG borrowed the budget run's older input scope", g.Scope.ProjectRevision, g.Scope.CommandKind)
	}
	if withCheckpoint {
		finishTaskWaitFixtureVideo(t, f, claim(), g, doc)
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, g.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	finishDAGNode(t, f, claim(), "failed")
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, g.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f, g
}

func finishTaskWaitFixtureVideo(t *testing.T, f admissionFixture, job workflow.LeasedJob, g workflow.DAG, doc creation.StoryboardDocument) {
	t.Helper()
	ctx := context.Background()
	budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, g.Scope.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	line, err := m1StageLine(budget.Lines, "video.image_to_video")
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("b", 64)
	attempt, err := prepareAttempt(f, ai.AttemptInput{WorkspaceID: f.wid, RunID: job.RunID, JobID: job.JobID,
		UnitID: budget.BaseUnitID, Number: 1, Selection: taskWaitLineSelection(t, f, line), Metadata: ai.AttemptMetadata{InputDigest: digest}})
	if err != nil {
		t.Fatal(err)
	}
	file, version := identity.NewID(), identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic paid clip',clock_timestamp())`, file, f.wid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at)
 VALUES($1,$2,$3,'ready',$4,64,'{"kind":"video","contentType":"video/mp4","width":64,"height":64,"durationSeconds":3,"streams":1}','dev-media-v1',clock_timestamp())`, version, f.wid, file, digest); err != nil {
		t.Fatal(err)
	}
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		jobs := workflowstore.New(tx)
		command, err := jobs.ReadExecutionCommand(ctx, job)
		if err != nil {
			return err
		}
		item := doc.Content.Shots[0].ID
		if command.Node.Key == "video_1" {
			item = doc.Content.Shots[1].ID
		}
		creates := creationstore.New(tx, creationstore.References{})
		out, err := creation.StageOutputTx(ctx, creates, creation.StageOutput{ID: identity.NewID(), WorkspaceID: f.wid, ProjectID: f.project,
			TaskID: job.VideoTaskID, RequestID: job.RequestID, RunID: job.RunID, JobID: job.JobID, AttemptID: attempt.ID, CreatorID: f.session.UserID,
			Kind: "video", ItemKey: item, InputDigest: digest, Digest: digest, FileID: file, FileVersionID: version, ByteSize: 64,
			ContentType: "video/mp4", Width: 64, Height: 64, DurationMS: 3000, CreatedAt: f.now()})
		if err != nil {
			return err
		}
		_, err = workflow.CompleteJobTx(ctx, jobs, job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			if err := creation.PublishStageOutputTx(ctx, creates, out, r.ID); err != nil {
				return err
			}
			return workflow.SaveDAGCheckpointTx(ctx, jobs, r, out.Digest)
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func taskWaitLineSelection(t *testing.T, f admissionFixture, line billing.QuoteLineSnapshot) ai.AttemptSelection {
	t.Helper()
	var s ai.AttemptSelection
	if err := f.db.QueryRow(`SELECT c.id::text,c.published_version_id::text,c.code,t.id::text,t.published_version_id::text,
 a.id::text,a.published_version_id::text,r.id::text,r.published_version_id::text,a.provider,a.model,v.account_ref,v.region
 FROM platform_capabilities c JOIN platform_capability_tiers t ON t.capability_id=c.id JOIN platform_routes r ON r.tier_id=t.id
 JOIN platform_route_versions v ON v.id=r.published_version_id JOIN platform_model_tier_assignments a ON a.id=v.assignment_id
 WHERE c.code=$1 AND t.id=$2`, line.CapabilityCode, line.TierID).Scan(&s.CapabilityID, &s.CapabilityVersionID, &s.CapabilityCode,
		&s.TierID, &s.TierVersionID, &s.AssignmentID, &s.AssignmentVersionID, &s.RouteID, &s.RouteVersionID,
		&s.Provider, &s.Model, &s.AccountRef, &s.Region); err != nil {
		t.Fatal(err)
	}
	return s
}
func TestDAGStoryboardRecoveryRejectsFinishedOrExpiredTask(t *testing.T) {
	for _, status := range []string{"succeeded", "user_not_continued"} {
		t.Run(status, func(t *testing.T) {
			f, g := failedStoryboardDAGFixture(t, false)
			if status == "user_not_continued" {
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				out := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{})
				if out.Status != "failed" {
					t.Fatal("fixture did not enter recovery", out)
				}
				before := marketingRepairFinancialSnapshot(t, f)
				wallet, err := f.db.BeginTx(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer wallet.Rollback()
				if err := billingstore.New(wallet).LockWallet(ctx, f.wid); err != nil {
					t.Fatal(err)
				}
				if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
					store := creationstore.New(tx, creationstore.References{})
					if err := recordTaskWaitTx(ctx, tx, store, f.wid, out.TaskID, creation.WaitForRecovery); err != nil {
						return err
					}
					var id string
					var deadline time.Time
					if err := tx.QueryRowContext(ctx, `SELECT id::text,expires_at FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2 AND task_revision=$3`, f.wid, out.TaskID, out.Revision).Scan(&id, &deadline); err != nil {
						return err
					}
					return creation.ExpireTaskWaitTx(ctx, waitTestClock{store, deadline}, f.wid, id)
				}); err != nil {
					t.Fatal(err)
				}
				if err := wallet.Rollback(); err != nil {
					t.Fatal(err)
				}
				if after := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(before, after) {
					t.Fatal("task expiry wrote funding effects before outbox consumption")
				}
			} else {
				seedTaskLifecycleStatus(t, f, g.Scope.TaskID, status)
			}
			_, err := f.dagRecovery().RecoverMerchant(context.Background(), f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}, reusableLocalCheckpoint)
			if !errors.Is(err, identity.ErrConflict) {
				t.Fatal("old storyboard recovery bypassed closed task policy", status, err)
			}
		})
	}
}

func TestDAGStoryboardRecoveryUsesConfirmedCommandRevision(t *testing.T) {
	f, g := failedStoryboardDAGFixture(t, false)
	result, err := f.dagRecovery().RecoverMerchant(context.Background(), f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}, reusableLocalCheckpoint)
	if err != nil || result.TargetCycle != 2 {
		t.Fatal("valid storyboard scope rejected because the original budget run has an older project revision", result, err)
	}
}
