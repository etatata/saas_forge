ALTER TABLE workspace_memberships ADD COLUMN revision bigint NOT NULL DEFAULT 0 CHECK(revision>=0);
ALTER TABLE identity_audit ADD COLUMN workspace_id uuid REFERENCES workspaces(id);
ALTER TABLE identity_audit ADD COLUMN details jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(details)='object');
ALTER TABLE registration_invitations ADD COLUMN invitation_kind text NOT NULL DEFAULT 'bootstrap' CHECK(invitation_kind IN ('bootstrap','workspace'));
ALTER TABLE registration_invitations ADD COLUMN target_workspace_id uuid REFERENCES workspaces(id);
ALTER TABLE registration_invitations ADD COLUMN issuer_user_id uuid REFERENCES merchant_users(id);
ALTER TABLE registration_invitations ADD COLUMN requested_role text NOT NULL DEFAULT 'owner' CHECK(requested_role IN ('owner','admin','member'));
ALTER TABLE registration_invitations ADD CONSTRAINT registration_invitation_scope_check CHECK(
 (invitation_kind='bootstrap' AND target_workspace_id IS NULL AND issuer_user_id IS NULL AND requested_role='owner')
 OR (invitation_kind='workspace' AND target_workspace_id IS NOT NULL AND issuer_user_id IS NOT NULL));
ALTER TABLE registration_invitations DROP CONSTRAINT registration_invitations_check;
ALTER TABLE registration_invitations DROP CONSTRAINT registration_invitations_check1;
ALTER TABLE registration_invitations ADD CONSTRAINT registration_revocation_exclusion_check CHECK(revoked_at IS NULL OR accepted_at IS NULL);
ALTER TABLE registration_invitations ADD CONSTRAINT registration_acceptance_fields_check CHECK(
 (accepted_at IS NULL AND accepted_user_id IS NULL AND accepted_workspace_id IS NULL AND accepted_event_id IS NULL AND accepted_payload_mac IS NULL AND accepted_key IS NULL)
 OR (accepted_at IS NOT NULL AND accepted_user_id IS NOT NULL AND accepted_workspace_id IS NOT NULL AND accepted_payload_mac IS NOT NULL AND accepted_key IS NOT NULL AND (accepted_event_id IS NOT NULL OR invitation_kind='workspace')));
DROP INDEX registration_one_pending_email_idx;
CREATE UNIQUE INDEX registration_pending_scope_email_idx ON registration_invitations(email,target_workspace_id) NULLS NOT DISTINCT WHERE revoked_at IS NULL AND accepted_at IS NULL;
CREATE TABLE workspace_invite_requests(
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 idempotency_key text NOT NULL CHECK(length(idempotency_key) BETWEEN 1 AND 128),
 payload_hash text NOT NULL,
 invitation_id uuid NOT NULL REFERENCES registration_invitations(id),
 PRIMARY KEY(workspace_id,actor_id,idempotency_key)
);
-- Retain one counter per workspace/account across removal and rejoining.
CREATE TABLE workspace_membership_versions(
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 last_revision bigint NOT NULL CHECK(last_revision>=0),
 PRIMARY KEY(workspace_id,user_id)
);
INSERT INTO workspace_membership_versions(workspace_id,user_id,last_revision)
 SELECT workspace_id,user_id,revision FROM workspace_memberships;
CREATE FUNCTION workspace_membership_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='UPDATE' AND (NEW.workspace_id IS DISTINCT FROM OLD.workspace_id OR NEW.user_id IS DISTINCT FROM OLD.user_id) THEN
  RAISE EXCEPTION 'membership identity is immutable';
 END IF;
 IF TG_OP='INSERT' OR NEW.role IS DISTINCT FROM OLD.role THEN
  INSERT INTO workspace_membership_versions(workspace_id,user_id,last_revision)
  VALUES(NEW.workspace_id,NEW.user_id,0)
  ON CONFLICT(workspace_id,user_id) DO UPDATE SET last_revision=workspace_membership_versions.last_revision+1
  RETURNING last_revision INTO NEW.revision;
 ELSE
  NEW.revision:=OLD.revision;
 END IF;
 RETURN NEW;
END
$$;
CREATE TRIGGER workspace_member_revision BEFORE INSERT OR UPDATE ON workspace_memberships
 FOR EACH ROW EXECUTE FUNCTION workspace_membership_revision();
