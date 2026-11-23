package assets

import (
	"bytes"
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"strings"
	"testing"
)

type uploadSnapshotValidator struct {
	Validator
	before func()
}

func (v uploadSnapshotValidator) Validate(ctx context.Context, path, mime string) (Media, error) {
	v.before()
	return v.Validator.Validate(ctx, path, mime)
}

func TestUploadPortFailuresRollbackAllOwnedFacts(t *testing.T) {
	for _, phase := range []string{"create-audit", "receive-audit", "final-metadata"} {
		t.Run(phase, func(t *testing.T) {
			f := fixture(t)
			ctx := context.Background()
			raw, input := pngInput(t)
			var upload Upload
			if phase != "create-audit" {
				var err error
				upload, err = f.s.Create(ctx, f.session, f.wid, input, "rollback")
				if err != nil {
					t.Fatal(err)
				}
			}
			if phase == "final-metadata" {
				if _, err := f.s.Put(ctx, f.session, f.wid, upload.ID, bytes.NewReader(raw)); err != nil {
					t.Fatal(err)
				}
				if _, err := f.db.Exec(`CREATE FUNCTION fail_final_metadata() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='asset_validated' THEN DROP TABLE asset_organizations; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_final_metadata AFTER INSERT ON identity_audit FOR EACH ROW EXECUTE FUNCTION fail_final_metadata()`); err != nil {
					t.Fatal(err)
				}
			} else {
				action := "asset_upload_created"
				if phase == "receive-audit" {
					action = "asset_upload_received"
				}
				if _, err := f.db.Exec(`CREATE FUNCTION fail_upload_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='` + action + `' THEN RAISE EXCEPTION 'test upload audit failed'; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_upload_audit BEFORE INSERT ON identity_audit FOR EACH ROW EXECUTE FUNCTION fail_upload_audit()`); err != nil {
					t.Fatal(err)
				}
			}
			snapshot := func() string {
				t.Helper()
				var out string
				if err := f.db.QueryRow(`SELECT jsonb_build_object('files',(SELECT jsonb_agg(to_jsonb(f) ORDER BY id) FROM files f),'versions',(SELECT jsonb_agg(to_jsonb(v) ORDER BY id) FROM file_versions v),'uploads',(SELECT jsonb_agg(to_jsonb(u) ORDER BY id) FROM upload_sessions u),'replicas',(SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM file_replicas r),'audit',(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM identity_audit a))::text`).Scan(&out); err != nil {
					t.Fatal(err)
				}
				return out
			}
			before := snapshot()
			if phase == "final-metadata" {
				f.s.validator = uploadSnapshotValidator{Validator: f.s.validator, before: func() { before = snapshot() }}
			}
			var err error
			switch phase {
			case "create-audit":
				_, err = f.s.Create(ctx, f.session, f.wid, input, "rollback")
			case "receive-audit":
				_, err = f.s.Put(ctx, f.session, f.wid, upload.ID, bytes.NewReader(raw))
			case "final-metadata":
				_, err = f.s.Complete(ctx, f.session, f.wid, upload.ID)
			}
			if err == nil {
				t.Fatal("injected failure accepted")
			}
			if phase != "final-metadata" && !strings.Contains(err.Error(), "test upload audit failed") {
				t.Fatalf("wrong failure: %v", err)
			}
			if phase == "final-metadata" {
				var pgerr *pgconn.PgError
				if !errors.As(err, &pgerr) || pgerr.Code != "42P01" {
					t.Fatalf("did not reach final metadata read: %v", err)
				}
			}
			if after := snapshot(); after != before {
				t.Fatal("upload failure changed files/version/session/replica/audit facts")
			}
		})
	}
}
