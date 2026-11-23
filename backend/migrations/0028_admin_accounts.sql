ALTER TABLE admin_users DROP CONSTRAINT admin_users_status_check;
ALTER TABLE admin_users ADD CONSTRAINT admin_users_status_check CHECK (status IN ('pending','active','disabled'));
-- Console-provisioned accounts stay pending until the mailbox owner sets a password and binds MFA.
ALTER TABLE admin_users ADD COLUMN activation_required boolean NOT NULL DEFAULT false;
ALTER TABLE admin_challenges DROP CONSTRAINT admin_challenges_purpose_check;
ALTER TABLE admin_challenges ADD CONSTRAINT admin_challenges_purpose_check CHECK (purpose IN ('verify_email','reset_password','activate_admin'));
ALTER TABLE workspaces ADD COLUMN restricted_at timestamptz;
ALTER TABLE workspaces ADD COLUMN restriction_reason text;
ALTER TABLE workspaces ADD COLUMN restricted_by uuid REFERENCES admin_users(id);
ALTER TABLE workspaces ADD CONSTRAINT workspace_restriction_check CHECK (
 (restricted_at IS NULL AND restriction_reason IS NULL AND restricted_by IS NULL)
 OR (restricted_at IS NOT NULL AND restricted_by IS NOT NULL AND length(btrim(restriction_reason)) BETWEEN 1 AND 500));
CREATE INDEX workspaces_created_idx ON workspaces(created_at,id);
CREATE INDEX merchant_users_created_idx ON merchant_users(created_at,id);
CREATE INDEX admin_users_created_idx ON admin_users(created_at,id);
CREATE INDEX identity_audit_actor_action_idx ON identity_audit(identity_domain,actor_id,action,occurred_at);
CREATE INDEX identity_audit_target_idx ON identity_audit(identity_domain,target_id,occurred_at);
CREATE INDEX registration_invitations_email_idx ON registration_invitations(email,created_at);
