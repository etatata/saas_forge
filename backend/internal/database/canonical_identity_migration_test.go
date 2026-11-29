package database

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	migrations "saasforge.local/backend/migrations-saasforge"
)

func migrationSubset(t *testing.T, names ...string) fstest.MapFS {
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

func TestCanonicalIdentityMigrationCopiesLegacyIdentityFacts(t *testing.T) {
	db := testDatabase(t)
	ctx := context.Background()
	prior := migrationFilesWithout(t,
		"0010_legacy_to_canonical.sql",
		"0014_legacy_conversion_audit.sql",
		"0021_canonical_identity.sql",
	)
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
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, migrationSubset(t,
		"0010_legacy_to_canonical.sql",
		"0014_legacy_conversion_audit.sql",
		"0021_canonical_identity.sql",
	)); err != nil {
		t.Fatal(err)
	}

	var status, locale, nickname, avatar string
	var securityVersion, revision int64
	var defaultWorkspace string
	if err := db.QueryRow(`SELECT status,security_version,nickname,ui_locale,profile_revision,default_workspace_id::text,avatar_version::text FROM users WHERE id='00000000-0000-0000-0000-000000000011'`).Scan(&status, &securityVersion, &nickname, &locale, &revision, &defaultWorkspace, &avatar); err != nil {
		t.Fatal(err)
	}
	if status != "disabled" || securityVersion != 4 || nickname != "Legacy" || locale != "en" || revision != 7 || defaultWorkspace != "00000000-0000-0000-0000-000000000001" || avatar != "00000000-0000-0000-0000-000000000012" {
		t.Fatalf("canonical user facts = %s/%d/%s/%s/%d/%s/%s", status, securityVersion, nickname, locale, revision, defaultWorkspace, avatar)
	}

	var avatarBytes int64
	if err := db.QueryRow(`SELECT byte_size FROM user_avatar_versions WHERE id='00000000-0000-0000-0000-000000000012'`).Scan(&avatarBytes); err != nil || avatarBytes != 128 {
		t.Fatalf("canonical avatar = %d, %v", avatarBytes, err)
	}
	var tokenSecurity int64
	var reauthenticated, revoked bool
	if err := db.QueryRow(`SELECT user_id::text,security_version,reauthenticated_at IS NOT NULL,revoked_at IS NOT NULL FROM sessions WHERE token_hash=repeat('b',64)`).Scan(new(string), &tokenSecurity, &reauthenticated, &revoked); err != nil {
		t.Fatal(err)
	}
	if tokenSecurity != 4 || !reauthenticated || !revoked {
		t.Fatalf("canonical session = %d/%t/%t", tokenSecurity, reauthenticated, revoked)
	}
	var kind, challengeUser string
	var consumed bool
	if err := db.QueryRow(`SELECT kind,user_id::text,consumed_at IS NOT NULL FROM auth_tokens WHERE token_hash=repeat('c',64)`).Scan(&kind, &challengeUser, &consumed); err != nil {
		t.Fatal(err)
	}
	if kind != "reset_password" || challengeUser != "00000000-0000-0000-0000-000000000011" || !consumed {
		t.Fatalf("canonical token = %s/%s/%t", kind, challengeUser, consumed)
	}
}
