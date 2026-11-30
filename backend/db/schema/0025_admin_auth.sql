ALTER TABLE admin_users
    ADD COLUMN IF NOT EXISTS email_verified_at timestamptz,
    ADD COLUMN IF NOT EXISTS mfa_ciphertext bytea,
    ADD COLUMN IF NOT EXISTS last_totp_counter bigint NOT NULL DEFAULT -1,
    ADD COLUMN IF NOT EXISTS activation_required boolean NOT NULL DEFAULT false;

-- A pre-enrollment session cannot establish an authenticated MFA session.
ALTER TABLE admin_sessions ADD COLUMN IF NOT EXISTS security_version bigint;
UPDATE admin_sessions SET revoked_at = COALESCE(revoked_at, now()), security_version = 0
WHERE security_version IS NULL;
ALTER TABLE admin_sessions ALTER COLUMN security_version SET NOT NULL;

CREATE OR REPLACE FUNCTION admin_users_bump_security_version() RETURNS trigger
LANGUAGE plpgsql AS $function$
BEGIN
    IF NEW.enabled IS DISTINCT FROM OLD.enabled
       OR NEW.email IS DISTINCT FROM OLD.email
       OR NEW.password_hash IS DISTINCT FROM OLD.password_hash
       OR NEW.permissions IS DISTINCT FROM OLD.permissions THEN
        NEW.security_version := GREATEST(NEW.security_version, OLD.security_version + 1);
    END IF;
    RETURN NEW;
END
$function$;
CREATE TRIGGER admin_users_security_version BEFORE UPDATE ON admin_users
FOR EACH ROW EXECUTE FUNCTION admin_users_bump_security_version();

CREATE TABLE admin_auth_budgets (
    bucket text PRIMARY KEY,
    attempts integer NOT NULL,
    started_at timestamptz NOT NULL
);

CREATE TABLE admin_auth_challenges (
    token_hash text PRIMARY KEY CHECK (length(token_hash) = 64),
    admin_user_id uuid NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
    purpose text NOT NULL CHECK (purpose IN ('verify_email','reset_password','activate_admin')),
    security_version bigint NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    delivered_at timestamptz,
    delivery_failed boolean NOT NULL DEFAULT false,
    consumed_at timestamptz
);
CREATE INDEX admin_auth_challenges_outstanding ON admin_auth_challenges(admin_user_id, purpose)
WHERE consumed_at IS NULL;

CREATE TABLE admin_auth_mail (
    id uuid PRIMARY KEY,
    token_hash text NOT NULL REFERENCES admin_auth_challenges(token_hash) ON DELETE CASCADE,
    encrypted_message bytea NOT NULL,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','sending','sent','failed')),
    attempts integer NOT NULL DEFAULT 0,
    lease_owner text,
    lease_until timestamptz,
    next_attempt_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX admin_auth_mail_pending ON admin_auth_mail(next_attempt_at, created_at)
WHERE state IN ('pending','sending');
