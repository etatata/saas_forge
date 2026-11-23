package application

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func claimCompose(t *testing.T, f admissionFixture) workflow.LeasedJob {
	t.Helper()
	j, found, err := workflowstore.NewLeases(f.transactions).Claim(context.Background(), identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "compose"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	return j
}
func publishWorkOutput(ctx context.Context, f admissionFixture, j workflow.LeasedJob, action, version string, file media.FileReference) (workflow.JobResult, media.WorkOutput, error) {
	var result workflow.JobResult
	var output media.WorkOutput
	err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		var err error
		result, err = workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: action, Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			if err := workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), r, strings.Repeat("c", 64)); err != nil {
				return err
			}
			output, err = BindComposedOutputTx(ctx, tx, r, version, file)
			if err != nil {
				return err
			}
			return nil
		})
		return err
	})
	if err != nil {
		return workflow.JobResult{}, media.WorkOutput{}, err
	}
	return result, output, nil
}

func TestWorkOutputPublishesExactSourceAndRejectsPostCommitBackfill(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	j := claimCompose(t, f)
	r, out, err := publishWorkOutput(ctx, f, j, identity.NewID(), v.ID, media.FileReference{FileID: file, VersionID: version})
	if err != nil {
		t.Fatal(err)
	}
	if out.File.FileID != file || out.File.VersionID != version || out.ResultID != r.ID || out.JobID != j.JobID || out.GraphID != g.ID || out.Cycle != 1 || out.Fence != j.Fence {
		t.Fatal("output lost exact immutable provenance")
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := BindComposedOutputTx(ctx, tx, r, v.ID, media.FileReference{FileID: file, VersionID: version})
		return err
	}); !errors.Is(err, workflow.ErrLeaseLost) {
		t.Fatal("committed result was accepted as a live publisher", err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM work_version_outputs`).Scan(&count); err != nil || count != 1 {
		t.Fatal("publication was duplicated", err)
	}
	t.Run("generic_success_without_binding", func(t *testing.T) {
		other, next := workVersionGraphFixture(t)
		v, err := other.service.PrepareWorkVersion(ctx, other.session, other.wid, other.project, workInput(next))
		if err != nil {
			t.Fatal(err)
		}
		file, version := workMetadataFileFixture(t, other)
		job := claimCompose(t, other)
		r, err := workflowstore.NewLeases(other.transactions).Complete(ctx, job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"})
		if err != nil {
			t.Fatal(err)
		}
		if err := other.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			_, err := BindComposedOutputTx(ctx, tx, r, v.ID, media.FileReference{FileID: file, VersionID: version})
			return err
		}); !errors.Is(err, workflow.ErrLeaseLost) {
			t.Fatal("late binding invented output provenance", err)
		}
		if err := other.db.QueryRow(`SELECT count(*) FROM work_version_outputs`).Scan(&count); err != nil || count != 0 {
			t.Fatal("late binding retained an output", err)
		}
	})
}

func TestWorkOutputRecoveryKeepsFirstFileEvenWhenSameBytesHaveNewIdentity(t *testing.T) {
	h := strings.Repeat("a", 64)
	spec := strings.Repeat("b", 64)
	f, leases, g := dagFixture(t, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "compose", Kind: "compose", InputDigest: h, SpecDigest: spec}, {Key: "other", Kind: "local_fixture", InputDigest: h, SpecDigest: spec}}})
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	ref := media.FileReference{FileID: file, VersionID: version}
	j := claimCompose(t, f)
	_, original, err := publishWorkOutput(ctx, f, j, identity.NewID(), v.ID, ref)
	if err != nil {
		t.Fatal(err)
	}
	finishDAGNode(t, f, claimDAGNode(t, leases), "failed")
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, g.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
	current := claimCompose(t, f)
	action := identity.NewID()
	newFile, newVersion := workMetadataFileFixture(t, f)
	if _, _, err := publishWorkOutput(ctx, f, current, action, v.ID, media.FileReference{FileID: newFile, VersionID: newVersion}); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("same digest changed an exact file identity", err)
	}
	_, restored, err := publishWorkOutput(ctx, f, current, action, v.ID, ref)
	if err != nil {
		t.Fatal(err)
	}
	if restored != original {
		t.Fatal("recovery rewrote first output provenance")
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		got, found, err := mediastore.New(tx).FindWorkOutput(ctx, f.wid, v.ID)
		if err != nil {
			return err
		}
		if !found || got != original {
			t.Fatal("stored output drifted after recovery")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
