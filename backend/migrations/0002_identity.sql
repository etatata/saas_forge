CREATE TABLE merchant_users (
    id uuid PRIMARY KEY,
    email text NOT NULL UNIQUE CHECK (email = lower(email)),
    password_hash text NOT NULL,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
    security_version bigint NOT NULL DEFAULT 1 CHECK (security_version > 0),
    email_verified_at timestamptz,
    nickname text NOT NULL DEFAULT '',
    ui_locale text NOT NULL DEFAULT 'zh-CN' CHECK (ui_locale IN ('zh-CN','en')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE admin_users (
    id uuid PRIMARY KEY,
    email text NOT NULL UNIQUE CHECK (email = lower(email)),
    password_hash text NOT NULL,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
    security_version bigint NOT NULL DEFAULT 1 CHECK (security_version > 0),
    email_verified_at timestamptz,
    nickname text NOT NULL DEFAULT '',
    ui_locale text NOT NULL DEFAULT 'zh-CN' CHECK (ui_locale IN ('zh-CN','en')),
    mfa_ciphertext bytea NOT NULL,
    mfa_key_ref text NOT NULL DEFAULT 'env:IDENTITY_KEY_HEX',
    last_totp_counter bigint NOT NULL DEFAULT -1,
    permissions jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(permissions) = 'array'),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE FUNCTION identity_security_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status IS DISTINCT FROM OLD.status OR NEW.password_hash IS DISTINCT FROM OLD.password_hash OR NEW.email IS DISTINCT FROM OLD.email THEN
        NEW.security_version := OLD.security_version + 1;
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER merchant_security_change BEFORE UPDATE ON merchant_users
    FOR EACH ROW EXECUTE FUNCTION identity_security_version();
CREATE TRIGGER admin_security_change BEFORE UPDATE ON admin_users
    FOR EACH ROW EXECUTE FUNCTION identity_security_version();

CREATE TABLE merchant_sessions (
    token_digest text PRIMARY KEY CHECK (length(token_digest) = 64),
    user_id uuid NOT NULL REFERENCES merchant_users(id),
    security_version bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    reauthenticated_at timestamptz,
    CHECK (expires_at > created_at)
);
CREATE INDEX merchant_sessions_user_idx ON merchant_sessions(user_id);
CREATE TABLE admin_sessions (
    token_digest text PRIMARY KEY CHECK (length(token_digest) = 64),
    user_id uuid NOT NULL REFERENCES admin_users(id),
    security_version bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    reauthenticated_at timestamptz,
    CHECK (expires_at > created_at)
);
CREATE INDEX admin_sessions_user_idx ON admin_sessions(user_id);

CREATE TABLE merchant_challenges (
    token_digest text PRIMARY KEY CHECK (length(token_digest) = 64),
    user_id uuid NOT NULL REFERENCES merchant_users(id),
    purpose text NOT NULL CHECK (purpose IN ('verify_email','reset_password')),
    security_version bigint NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    delivery_failed boolean NOT NULL DEFAULT false,
    delivered_at timestamptz,
    CHECK (expires_at > created_at)
);
CREATE INDEX merchant_challenges_user_idx ON merchant_challenges(user_id,purpose,created_at);
CREATE TABLE admin_challenges (
    token_digest text PRIMARY KEY CHECK (length(token_digest) = 64),
    user_id uuid NOT NULL REFERENCES admin_users(id),
    purpose text NOT NULL CHECK (purpose IN ('verify_email','reset_password')),
    security_version bigint NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    delivery_failed boolean NOT NULL DEFAULT false,
    delivered_at timestamptz,
    CHECK (expires_at > created_at)
);
CREATE INDEX admin_challenges_user_idx ON admin_challenges(user_id,purpose,created_at);

CREATE TABLE identity_login_limits (
    identity_domain text NOT NULL CHECK (identity_domain IN ('merchant','admin')),
    bucket text NOT NULL,
    attempts integer NOT NULL CHECK (attempts >= 0),
    started_at timestamptz NOT NULL,
    PRIMARY KEY(identity_domain, bucket)
);
CREATE TABLE identity_audit (
    id uuid PRIMARY KEY,
    identity_domain text NOT NULL CHECK (identity_domain IN ('merchant','admin')),
    actor_id uuid,
    actor_ref text,
    target_id uuid,
    action text NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE identity_mail_outbox (
    id uuid PRIMARY KEY,
    identity_domain text NOT NULL CHECK (identity_domain IN ('merchant','admin')),
    user_id uuid NOT NULL,
    token_digest text NOT NULL,
    encrypted_message bytea NOT NULL,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','sending','sent','failed')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    lease_owner text,
    lease_until timestamptz,
    next_attempt_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX identity_mail_pending_idx ON identity_mail_outbox(state,next_attempt_at,created_at,id);
