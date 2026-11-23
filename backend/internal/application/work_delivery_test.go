package application

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
)

func TestWorkPackageItemRollbackKeepsAuthorizedTransactionUsable(t *testing.T) {
	f := admissionFixtureFor(t)
	ctx := context.Background()
	err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE package_savepoint_fixture(id int PRIMARY KEY) ON COMMIT DROP`); err != nil {
			return err
		}
		itemErr, txErr := f.transactions.WithWorkItemTx(ctx, tx, func() error {
			if _, err := tx.ExecContext(ctx, `INSERT INTO package_savepoint_fixture VALUES (1)`); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO package_savepoint_fixture VALUES (1)`)
			return err
		})
		if txErr != nil || itemErr == nil {
			t.Fatalf("item failure escaped its savepoint: %v, %v", itemErr, txErr)
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM package_savepoint_fixture`).Scan(&count); err != nil || count != 0 {
			t.Fatalf("item left writes or aborted its outer transaction: %d, %v", count, err)
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO package_savepoint_fixture VALUES (2)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func assertWorkPackageOldFacts(t *testing.T, f admissionFixture, ref WorkFileResource, product string) {
	t.Helper()
	ctx := context.Background()
	update := func(revision, price string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]string{"name": "咖啡", "price": price, "currency": "CNY"})
		if _, err := f.service.assets.SaveProfileVersion(ctx, f.session, f.wid, product, assets.ProfileVersionInput{
			ExpectedRevision: revision, Data: raw, Files: []assets.ProfileFile{},
		}); err != nil {
			t.Fatal(err)
		}
	}
	update("1", "12")
	missing := ref
	missing.WorkVersionID = kernel.NewID()
	selection := []WorkPackageSelection{{Resource: missing}, {Resource: ref}}
	result, err := f.service.ReadSelectedWorkPackage(ctx, f.session, f.wid, f.project, selection)
	if err != nil || len(result.Archive) != 0 || len(result.Restricted) != 2 || result.Restricted[0] != missing.WorkVersionID || result.Restricted[1] != ref.WorkVersionID ||
		len(result.FactsConfirmations) != 1 || result.FactsConfirmations[0].WorkVersionID != ref.WorkVersionID {
		t.Fatalf("work package lost its per-version difference: %+v, %v", result, err)
	}
	selection[1].Confirmation = result.FactsConfirmations[0].Confirmation
	result, err = f.service.ReadSelectedWorkPackage(ctx, f.session, f.wid, f.project, selection)
	if err != nil || len(result.Archive) == 0 || len(result.Restricted) != 1 || result.Restricted[0] != missing.WorkVersionID || len(result.FactsConfirmations) != 0 {
		t.Fatalf("confirmed version did not yield a partial archive: %+v, %v", result.Restricted, err)
	}
	update("2", "10")
}

func assertWorkPackageAndMaterialGate(t *testing.T, f admissionFixture, ref WorkFileResource, store filevault.ObjectStore, validator filevault.Validator) {
	t.Helper()
	ctx := context.Background()
	for _, use := range []media.WorkFilePurpose{media.WorkOriginalDownload, media.WorkExport, media.WorkMaterialReuse} {
		if err := f.service.RequireWorkFileAccess(ctx, f.session, f.wid, ref, use); !errors.Is(err, kernel.ErrForbidden) {
			t.Fatal("unaccepted work admitted a non-review purpose", use, err)
		}
	}
	bindings := 0
	bind := func(_ context.Context, tx *sql.Tx, exact WorkFileResource) error {
		if tx == nil || exact != ref {
			t.Fatalf("material binding lost the authorized source: %+v", exact)
		}
		bindings++
		return nil
	}
	if err := f.service.BindWorkMaterial(ctx, f.session, f.wid, ref, bind); !errors.Is(err, kernel.ErrForbidden) || bindings != 0 {
		t.Fatalf("unaccepted version reached material binding: %v", err)
	}
	if _, err := f.service.SaveWorkMaterial(ctx, f.session, f.wid, ref, ""); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatalf("unaccepted work reached the material library: %v", err)
	}
	denied, err := f.service.ReadWorkPackage(ctx, f.session, f.wid, ref.ProjectID, []WorkFileResource{ref})
	if err != nil || len(denied.Archive) != 0 || len(denied.Restricted) != 1 || denied.Restricted[0] != ref.WorkVersionID {
		t.Fatalf("unaccepted version escaped the package gate: %+v, %v", denied.Restricted, err)
	}

	view, err := f.service.ReadWorkVersion(ctx, f.session, f.wid, ref.ProjectID, ref.WorkVersionID)
	if err != nil || view.Output == nil {
		t.Fatal(err)
	}
	assessments := NewWorkAssessments(f.transactions, f.service, axesConfig())
	if _, err = assessments.RecordAdminDecision(ctx, axesAdmin(t, f), f.wid, axesInput(view.Version, *view.Output, media.QualityStream, "passed", "CONFIRMED_FACTS_MATCH", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err = assessments.RecordAcceptance(ctx, f.session, f.wid, ref.ProjectID, axesInput(view.Version, *view.Output, media.AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE", 0)); err != nil {
		t.Fatal(err)
	}

	originalAssets := f.service.assets
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), workFileTestObjects{
		ObjectStore: store,
		beforePath: func() error {
			_, err := assessments.RecordMachineReview(ctx, f.wid, axesInput(view.Version, *view.Output, media.MachineReviewStream, "rejected", "POLICY_REJECTED", 1))
			return err
		},
	}, validator, f.now)
	late, err := f.service.ReadWorkPackage(ctx, f.session, f.wid, ref.ProjectID, []WorkFileResource{ref})
	f.service.assets = originalAssets
	if err != nil || len(late.Archive) != 0 || len(late.Restricted) != 1 {
		t.Fatalf("late rejection released archive: %+v, %v", late.Restricted, err)
	}
	var protections int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_delivery_resource_bindings WHERE workspace_id=$1 AND work_version_id=$2`, f.wid, ref.WorkVersionID).Scan(&protections); err != nil || protections != 0 {
		t.Fatalf("late rejection left %d delivery bindings: %v", protections, err)
	}
	if _, err = assessments.RecordMachineReview(ctx, f.wid, axesInput(view.Version, *view.Output, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 2)); err != nil {
		t.Fatal(err)
	}
	single, err := f.service.ReadWorkFile(ctx, f.session, f.wid, ref, WorkReviewPlayback)
	singleDigest := sha256.Sum256(single)
	if err != nil || int64(len(single)) != view.Output.File.ByteSize || hex.EncodeToString(singleDigest[:]) != ref.SHA256 {
		t.Fatal("first single-file read did not protect and serve the exact file", err)
	}

	missing := ref
	missing.WorkVersionID = kernel.NewID()
	if err = f.service.BindWorkMaterial(ctx, f.session, f.wid, missing, bind); !errors.Is(err, kernel.ErrNotFound) || bindings != 0 {
		t.Fatalf("missing version reached material binding: %v", err)
	}
	pack, err := f.service.ReadWorkPackage(ctx, f.session, f.wid, ref.ProjectID, []WorkFileResource{missing, ref})
	if err != nil || len(pack.Restricted) != 1 || pack.Restricted[0] != missing.WorkVersionID {
		t.Fatalf("package replaced a missing selection: %+v, %v", pack.Restricted, err)
	}
	archive, err := zip.NewReader(bytes.NewReader(pack.Archive), int64(len(pack.Archive)))
	if err != nil || len(archive.File) != 1 || archive.File[0].Name != ref.WorkVersionID+".mp4" {
		t.Fatal("wrong package entry", err)
	}
	file, err := archive.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	raw, err := io.ReadAll(file)
	sum := sha256.Sum256(raw)
	if err != nil || hex.EncodeToString(sum[:]) != ref.SHA256 {
		t.Fatal("package did not preserve the exact version bytes", err)
	}
	if err = f.service.BindWorkMaterial(ctx, f.session, f.wid, ref, bind); err != nil || bindings != 1 {
		t.Fatalf("authorized exact version did not reach binding: %v", err)
	}
	if _, err := f.db.Exec(`INSERT INTO asset_work_materials
		(id,workspace_id,project_id,task_id,work_version_id,file_id,file_version_id,file_sha256,created_by)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, kernel.NewID(), f.wid, kernel.NewID(), ref.TaskID, ref.WorkVersionID,
		ref.FileID, ref.FileVersionID, ref.SHA256, f.session.UserID); err == nil {
		t.Fatal("material database accepted a different project for the exact work")
	}
	material, err := f.service.SaveWorkMaterial(ctx, f.session, f.wid, ref, "")
	if err != nil || material.FileID != ref.FileID || material.FileVersionID != ref.FileVersionID || material.WorkVersionID != ref.WorkVersionID || material.SHA256 != ref.SHA256 {
		t.Fatalf("material library lost the exact file reference: %+v, %v", material, err)
	}
	again, err := f.service.SaveWorkMaterial(ctx, f.session, f.wid, ref, "")
	if err != nil || again.ID != material.ID {
		t.Fatalf("material retry created a different reference: %+v, %v", again, err)
	}
	items, err := f.service.ListWorkMaterials(ctx, f.session, f.wid, "")
	if err != nil || len(items.Items) != 1 || items.Items[0].ID != material.ID {
		t.Fatalf("material reference is not discoverable: %+v, %v", items, err)
	}
	fault := errors.New("synthetic material binding failure")
	err = f.service.BindWorkMaterial(ctx, f.session, f.wid, ref, func(ctx context.Context, tx *sql.Tx, exact WorkFileResource) error {
		if _, err := tx.ExecContext(ctx, `UPDATE projects SET name='rolled-back test write' WHERE workspace_id=$1 AND id=$2`, f.wid, exact.ProjectID); err != nil {
			return err
		}
		return fault
	})
	if !errors.Is(err, fault) {
		t.Fatal("binding failure was lost", err)
	}
	var changed bool
	if err := f.db.QueryRow(`SELECT name='rolled-back test write' FROM projects WHERE workspace_id=$1 AND id=$2`, f.wid, ref.ProjectID).Scan(&changed); err != nil || changed {
		t.Fatal("failed material binding left a write", changed, err)
	}
}
