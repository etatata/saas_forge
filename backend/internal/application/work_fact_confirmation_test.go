package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
)

func TestWorkFactConfirmationTracksFrozenRevisionAndInvalidatesAfterAProductEdit(t *testing.T) {
	f, initial := workVersionGraphFixture(t)
	ctx := context.Background()
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "objects"))
	if err != nil {
		t.Fatal(err)
	}
	products := assets.New(AssetsConfig(f.auth, f.transactions, f.creation), objects, filevault.DockerValidator{}, f.now)
	product, err := products.CreateProfile(ctx, f.session, f.wid, "product", "咖啡")
	if err != nil {
		t.Fatal(err)
	}
	first, err := products.CreateProfileVersion(ctx, f.session, f.wid, product.ID, []byte(`{"price":"10","currency":"CNY","salesStatus":"在售"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = products.SnapshotProfile(ctx, f.session, f.wid, f.project, product.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	graph := newWorkGraphForTask(t, f, initial.Scope.TaskID, "production-product-snapshot")
	version, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(graph))
	if err != nil {
		t.Fatal(err)
	}
	ref := WorkFileResource{ProjectID: f.project, TaskID: version.TaskID, WorkVersionID: version.ID, FileID: kernel.NewID(), FileVersionID: kernel.NewID(), SHA256: strings.Repeat("a", 64)}
	check := func(use WorkFilePurpose, token ...string) error {
		return f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			return f.service.requireWorkFacts(ctx, tx, f.wid, version, ref, use, token)
		})
	}
	if err := check(WorkExport); err != nil {
		t.Fatal(err)
	}
	edit := func(revision, price string) {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"name": "咖啡", "price": price, "currency": "CNY", "salesStatus": "停售"})
		if _, err := products.SaveProfileVersion(ctx, f.session, f.wid, product.ID, assets.ProfileVersionInput{ExpectedRevision: revision, Data: data, Files: []assets.ProfileFile{}}); err != nil {
			t.Fatal(err)
		}
	}
	edit("1", "12")
	var warning *WorkFactsConfirmation
	if err := check(WorkExport); !errors.As(err, &warning) || len(warning.Changes) != 1 || warning.Changes[0].Before.Price != "10" || warning.Changes[0].Current.Price != "12" {
		t.Fatalf("wrong export confirmation: %+v, %v", warning, err)
	}
	if err := check(WorkExport, warning.Confirmation); err != nil {
		t.Fatalf("exact export confirmation rejected: %v", err)
	}
	if err := check(media.WorkMaterialReuse, warning.Confirmation); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("export confirmation accepted for a different purpose: %v", err)
	}
	edit("2", "15")
	if err := check(WorkExport, warning.Confirmation); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("stale confirmation accepted after edit: %v", err)
	}
}
