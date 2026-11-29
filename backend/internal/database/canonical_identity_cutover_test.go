package database

import (
	"context"
	"io/fs"
	"sort"
	"testing"
	"testing/fstest"

	migrations "saasforge.local/backend/migrations-saasforge"
)

func migrationFilesIncluding(t *testing.T, names ...string) fstest.MapFS {
	t.Helper()
	excluded := make(map[string]struct{}, len(names))
	for _, name := range names {
		excluded[name] = struct{}{}
	}
	files := migrationFilesWithout(t, names...)
	for name := range excluded {
		data, err := fs.ReadFile(migrations.Files, name)
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	return files
}

func migrationFilesNamed(t *testing.T, names ...string) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	for _, name := range names {
		data, err := fs.ReadFile(migrations.Files, name)
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	return files
}

func migrationFilesBefore(t *testing.T, first string) fstest.MapFS {
	t.Helper()
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && entry.Name() < first {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return migrationFilesNamed(t, names...)
}

func TestCanonicalIdentityCutoverSnapshotsReconcilesAndDropsLegacyRelations(t *testing.T) {
	db := testDatabase(t)
	ctx := context.Background()
	prior := migrationFilesBefore(t, "0010_legacy_to_canonical.sql")
	if err := Migrate(ctx, db, prior); err != nil {
		t.Fatal(err)
	}
	_, err := db.Exec(`
CREATE TABLE merchant_users (
    id uuid PRIMARY KEY,
    email text NOT NULL,
    password_hash text NOT NULL,
    status text NOT NULL,
    security_version bigint NOT NULL,
    email_verified_at timestamptz,
    nickname text NOT NULL,
    ui_locale text NOT NULL,
    default_workspace_id uuid,
    profile_revision bigint NOT NULL,
    avatar_version uuid,
    created_at timestamptz NOT NULL
);
CREATE TABLE merchant_avatar_versions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL,
    sha256 text NOT NULL,
    byte_size bigint NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE TABLE merchant_sessions (
    token_digest text PRIMARY KEY,
    user_id uuid NOT NULL,
    security_version bigint NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    reauthenticated_at timestamptz
);
CREATE TABLE merchant_challenges (
    token_digest text PRIMARY KEY,
    user_id uuid NOT NULL,
    purpose text NOT NULL,
    security_version bigint NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    delivery_failed boolean NOT NULL DEFAULT false,
    delivered_at timestamptz
);
CREATE TABLE workspace_memberships (workspace_id uuid NOT NULL, user_id uuid NOT NULL, role text NOT NULL);
CREATE TABLE registration_invitations (
    id uuid PRIMARY KEY,
    email text NOT NULL,
    token_digest text NOT NULL,
    issuer_ref text NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    delivered_at timestamptz,
    delivery_failed boolean NOT NULL DEFAULT false,
    accepted_at timestamptz,
    accepted_user_id uuid REFERENCES merchant_users(id),
    accepted_workspace_id uuid,
    accepted_event_id uuid,
    accepted_payload_mac text,
    accepted_key text,
    invitation_kind text NOT NULL DEFAULT 'bootstrap',
    target_workspace_id uuid,
    issuer_user_id uuid,
    requested_role text NOT NULL DEFAULT 'member'
);
ALTER TABLE identity_audit ADD COLUMN identity_domain text;
INSERT INTO workspaces(id,name,slug) VALUES ('00000000-0000-0000-0000-000000000001','Migrated','migrated');
INSERT INTO merchant_users(id,email,password_hash,status,security_version,email_verified_at,nickname,ui_locale,default_workspace_id,profile_revision,created_at)
VALUES ('00000000-0000-0000-0000-000000000011','legacy@example.test','hash','disabled',4,'2026-11-01T00:00:00Z','Legacy','en','00000000-0000-0000-0000-000000000001',7,'2026-10-01T00:00:00Z');
INSERT INTO workspace_memberships(workspace_id,user_id,role)
VALUES ('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','member');
INSERT INTO merchant_avatar_versions(id,user_id,sha256,byte_size,created_at)
VALUES ('00000000-0000-0000-0000-000000000012','00000000-0000-0000-0000-000000000011',repeat('a',64),128,'2026-11-02T00:00:00Z');
UPDATE merchant_users SET avatar_version='00000000-0000-0000-0000-000000000012' WHERE id='00000000-0000-0000-0000-000000000011';
INSERT INTO merchant_sessions(token_digest,user_id,security_version,created_at,expires_at,reauthenticated_at)
VALUES (repeat('b',64),'00000000-0000-0000-0000-000000000011',4,'2026-11-03T00:00:00Z','2026-12-03T00:00:00Z','2026-11-04T00:00:00Z');
INSERT INTO merchant_challenges(token_digest,user_id,purpose,security_version,created_at,expires_at,delivered_at)
VALUES (repeat('c',64),'00000000-0000-0000-0000-000000000011','reset_password',4,'2026-11-05T00:00:00Z','2026-11-12T00:00:00Z','2026-11-05T01:00:00Z');
INSERT INTO registration_invitations(id,email,token_digest,issuer_ref,created_at,expires_at,accepted_user_id)
VALUES ('00000000-0000-0000-0000-000000000013','legacy@example.test',repeat('d',64),'legacy',now(),now()+interval '1 day','00000000-0000-0000-0000-000000000011');
INSERT INTO identity_audit(id,actor_id,action,identity_domain)
VALUES ('00000000-0000-0000-0000-000000000014','00000000-0000-0000-0000-000000000011','login','merchant');
INSERT INTO admin_users(id,email,permissions)
VALUES ('00000000-0000-0000-0000-000000000015','admin@example.test','["merchant.read","merchant.manage","catalog.read"]');
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, migrationFilesIncluding(t,
		"0010_legacy_to_canonical.sql",
		"0014_legacy_conversion_audit.sql",
		"0021_canonical_identity.sql",
		"0022_legacy_identity_cutover.sql",
	)); err != nil {
		t.Fatal(err)
	}

	for _, table := range []string{"merchant_users", "merchant_avatar_versions", "merchant_sessions", "merchant_challenges", "workspace_memberships"} {
		var exists bool
		if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=current_schema() AND table_name=$1)`, table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists {
			t.Fatalf("legacy table %s survived cutover", table)
		}
	}
	var status, checksum string
	if err := db.QueryRow(`SELECT status,canonical_checksum FROM legacy_identity_cutover_runs WHERE source_table='merchant_users'`).Scan(&status, &checksum); err != nil || status != "dropped" || checksum == "" {
		t.Fatalf("user cutover status/checksum = %s/%s, %v", status, checksum, err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM legacy_identity_cutover_snapshots WHERE source_table IN ('merchant_users','merchant_sessions','merchant_challenges','workspace_memberships','registration_invitations','identity_audit')`).Scan(&count); err != nil || count != 6 {
		t.Fatalf("cutover snapshots = %d, %v", count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM workspace_members WHERE user_id='00000000-0000-0000-0000-000000000011'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("canonical membership = %d, %v", count, err)
	}
	var invitationUser, auditDomain string
	if err := db.QueryRow(`SELECT accepted_user_id::text FROM registration_invitations WHERE id='00000000-0000-0000-0000-000000000013'`).Scan(&invitationUser); err != nil || invitationUser != "00000000-0000-0000-0000-000000000011" {
		t.Fatalf("invitation user = %s, %v", invitationUser, err)
	}
	if err := db.QueryRow(`SELECT identity_domain FROM identity_audit WHERE id='00000000-0000-0000-0000-000000000014'`).Scan(&auditDomain); err != nil || auditDomain != "user" {
		t.Fatalf("audit domain = %s, %v", auditDomain, err)
	}
	var permissions []byte
	if err := db.QueryRow(`SELECT permissions FROM admin_users WHERE id='00000000-0000-0000-0000-000000000015'`).Scan(&permissions); err != nil {
		t.Fatal(err)
	}
	if string(permissions) != `["catalog.read", "user.manage", "user.read"]` && string(permissions) != `["catalog.read","user.manage","user.read"]` {
		t.Fatalf("admin permissions = %s", permissions)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version >= '0022_legacy_identity_cutover.sql'`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, migrations.Files); err != nil {
		t.Fatalf("cutover replay: %v", err)
	}
	if err := db.QueryRow(`SELECT status FROM legacy_identity_cutover_runs WHERE source_table='merchant_users'`).Scan(&status); err != nil || status != "dropped" {
		t.Fatalf("replayed user cutover status = %s, %v", status, err)
	}
}

func TestCanonicalIdentityCutoverBlocksUnresolvedRowsBeforeDrop(t *testing.T) {
	db := testDatabase(t)
	ctx := context.Background()
	prior := migrationFilesBefore(t, "0010_legacy_to_canonical.sql")
	if err := Migrate(ctx, db, prior); err != nil {
		t.Fatal(err)
	}
	_, err := db.Exec(`
CREATE TABLE merchant_users (id uuid PRIMARY KEY, email text NOT NULL, password_hash text NOT NULL, status text NOT NULL, security_version bigint NOT NULL, email_verified_at timestamptz, nickname text NOT NULL, ui_locale text NOT NULL, created_at timestamptz NOT NULL);
INSERT INTO users(id,email) VALUES ('00000000-0000-0000-0000-000000000010','same@example.test');
INSERT INTO merchant_users(id,email,password_hash,status,security_version,nickname,ui_locale,created_at) VALUES ('00000000-0000-0000-0000-000000000011','same@example.test','hash','active',1,'legacy','en',now());
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, migrationFilesIncluding(t,
		"0010_legacy_to_canonical.sql",
		"0014_legacy_conversion_audit.sql",
		"0021_canonical_identity.sql",
		"0022_legacy_identity_cutover.sql",
	)); err == nil {
		t.Fatal("unresolved legacy row was dropped")
	}
	var exists bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=current_schema() AND table_name='merchant_users')`).Scan(&exists); err != nil || !exists {
		t.Fatalf("legacy table after blocked cutover exists=%t err=%v", exists, err)
	}
}
