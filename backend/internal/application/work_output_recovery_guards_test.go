package application

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func recoveredWorkOutputFixture(t *testing.T) (admissionFixture, media.WorkVersion, media.FileReference, workflow.LeasedJob) {
	t.Helper()
	ctx := context.Background()
	h, spec := strings.Repeat("a", 64), strings.Repeat("b", 64)
	f, leases, g := dagFixture(t, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "compose", Kind: "compose", InputDigest: h, SpecDigest: spec}, {Key: "other", Kind: "local_fixture", InputDigest: h, SpecDigest: spec}}})
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	ref := media.FileReference{FileID: file, VersionID: version}
	if _, _, err := publishWorkOutput(ctx, f, claimCompose(t, f), identity.NewID(), v.ID, ref); err != nil {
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
	return f, v, ref, claimCompose(t, f)
}

func workStateSnapshot(t *testing.T, f admissionFixture) map[string]string {
	t.Helper()
	out := workLegacySnapshot(t, f)
	for _, table := range []string{"works", "work_versions", "work_version_outputs", "workflow_dag_checkpoints"} {
		var raw string
		if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text),'[]')::text FROM ` + table + ` x`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out[table] = raw
	}
	return out
}

func TestWorkOutputRecoveryRequiresCurrentCheckpointAndExactDigest(t *testing.T) {
	for _, kind := range []string{"missing_checkpoint", "wrong_checkpoint_digest"} {
		t.Run(kind, func(t *testing.T) {
			f, v, ref, j := recoveredWorkOutputFixture(t)
			ctx := context.Background()
			before := workStateSnapshot(t, f)
			err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
				_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
					if kind == "wrong_checkpoint_digest" {
						if err := workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), r, strings.Repeat("d", 64)); err != nil {
							return err
						}
					}
					_, err := BindComposedOutputTx(ctx, tx, r, v.ID, ref)
					return err
				})
				return err
			})
			if !errors.Is(err, identity.ErrConflict) {
				t.Fatal("restored file bypassed current result checkpoint", kind, err)
			}
			if !reflect.DeepEqual(before, workStateSnapshot(t, f)) {
				t.Fatal("rejected restored output retained partial result or checkpoint")
			}
		})
	}
}
