package catalog

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
)

func TestOperationParameterUpgradePreservesValidDraftBase(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	older := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() < "0034" {
			data, err := fs.ReadFile(migrations.Files, entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			older[entry.Name()] = &fstest.MapFile{Data: data}
		}
	}
	if err = database.Migrate(ctx, db, older); err != nil {
		t.Fatal(err)
	}
	actor, err := catalogtest.Admin(ctx, db, "upgrade-parameters@example.test")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO platform_operation_parameter_versions(id,parameter_key,version,state,value,reason,created_by,created_at,published_by,published_at)
 VALUES(gen_random_uuid(),'member_fee_limit_single',1,'published','500','seed',$1,now()-interval '3 hours',$1,now()-interval '3 hours'),
 (gen_random_uuid(),'member_fee_limit_single',2,'published','400','second',$1,now()-interval '2 hours',$1,now()-interval '2 hours'),
 (gen_random_uuid(),'member_fee_limit_single',3,'draft','300','third draft',$1,now()-interval '1 hour',NULL,NULL)`, actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = database.Migrate(ctx, db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var base int
	if err = db.QueryRow(`SELECT base_version FROM platform_operation_parameter_versions WHERE parameter_key='member_fee_limit_single' AND version=3`).Scan(&base); err != nil || base != 2 {
		t.Fatalf("upgrade draft base %d: %v", base, err)
	}
}
