CREATE TABLE registration_invitations (
 id uuid PRIMARY KEY,
 email text NOT NULL CHECK(email=lower(email)),
 token_digest text NOT NULL UNIQUE CHECK(length(token_digest)=64),
 issuer_ref text NOT NULL,
 created_at timestamptz NOT NULL,
 expires_at timestamptz NOT NULL CHECK(expires_at>created_at),
 revoked_at timestamptz,
 delivered_at timestamptz,
 delivery_failed boolean NOT NULL DEFAULT false,
 accepted_at timestamptz,
 accepted_user_id uuid REFERENCES merchant_users(id),
 accepted_workspace_id uuid REFERENCES workspaces(id),
 accepted_event_id uuid,
 accepted_payload_mac text,
 accepted_key text,
 CHECK((accepted_at IS NULL AND accepted_user_id IS NULL AND accepted_workspace_id IS NULL AND accepted_event_id IS NULL AND accepted_payload_mac IS NULL AND accepted_key IS NULL)
 OR (accepted_at IS NOT NULL AND accepted_user_id IS NOT NULL AND accepted_workspace_id IS NOT NULL AND accepted_event_id IS NOT NULL AND accepted_payload_mac IS NOT NULL AND accepted_key IS NOT NULL)),
 CHECK(revoked_at IS NULL OR accepted_at IS NULL)
);
CREATE UNIQUE INDEX registration_one_pending_email_idx ON registration_invitations(email)
 WHERE revoked_at IS NULL AND accepted_at IS NULL;
CREATE TABLE onboarding_eligibility_events (
 id uuid PRIMARY KEY,
 user_id uuid NOT NULL UNIQUE REFERENCES merchant_users(id),
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 registration_invite_id uuid NOT NULL UNIQUE REFERENCES registration_invitations(id),
 event_type text NOT NULL CHECK(event_type='invited_registration'),
 decision text NOT NULL CHECK(decision='not_configured'),
 rule_version text CHECK(rule_version IS NULL),
 created_at timestamptz NOT NULL
);
ALTER TABLE registration_invitations ADD CONSTRAINT registration_event_fk
 FOREIGN KEY(accepted_event_id) REFERENCES onboarding_eligibility_events(id);
ALTER TABLE identity_mail_outbox ALTER COLUMN user_id DROP NOT NULL;
ALTER TABLE identity_mail_outbox ADD COLUMN message_kind text NOT NULL DEFAULT 'account_challenge'
 CHECK(message_kind IN ('account_challenge','registration_invitation'));
ALTER TABLE identity_mail_outbox ADD COLUMN registration_invite_id uuid REFERENCES registration_invitations(id);
ALTER TABLE identity_mail_outbox ADD CONSTRAINT identity_mail_target_check
 CHECK((message_kind='account_challenge' AND user_id IS NOT NULL AND registration_invite_id IS NULL)
 OR (message_kind='registration_invitation' AND user_id IS NULL AND registration_invite_id IS NOT NULL AND identity_domain='merchant'));
