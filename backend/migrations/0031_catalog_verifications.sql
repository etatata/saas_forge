-- Verification evidence is append-only and contains no credentials or temporary URLs.
CREATE TABLE platform_catalog_verifications (
 id uuid PRIMARY KEY,
 object_kind text NOT NULL CHECK(object_kind IN ('capability','route','tier_price','skill')),
 object_id uuid NOT NULL,
 capability_code text NOT NULL CHECK(capability_code ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$'),
 provider text NOT NULL CHECK(provider ~ '^[a-z][a-z0-9_-]{1,31}$'),
 account_ref text NOT NULL CHECK(account_ref ~ '^[a-z0-9][a-z0-9-]{1,62}$'),
 region text NOT NULL CHECK(region ~ '^[a-z]{2}(-[a-z0-9]+)+$'),
 model text NOT NULL CHECK(char_length(model) BETWEEN 1 AND 100),
 request_id text NOT NULL CHECK(char_length(request_id) BETWEEN 1 AND 255),
 external_id text NOT NULL CHECK(char_length(external_id) BETWEEN 1 AND 255),
 input_spec jsonb NOT NULL CHECK(jsonb_typeof(input_spec)='object'),
 output_spec jsonb NOT NULL CHECK(jsonb_typeof(output_spec)='object'),
 recovery_spec jsonb NOT NULL CHECK(jsonb_typeof(recovery_spec)='object'),
 usage jsonb NOT NULL CHECK(jsonb_typeof(usage)='object'),
 cost jsonb NOT NULL CHECK(jsonb_typeof(cost)='object'),
 state text NOT NULL CHECK(state IN ('verified','rejected')),
 evidence_ref text NOT NULL CHECK(char_length(evidence_ref) BETWEEN 1 AND 255),
 verified_by uuid NOT NULL REFERENCES admin_users(id),
 verified_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL,
 UNIQUE(object_kind,object_id,request_id)
);
CREATE INDEX platform_catalog_verifications_capability ON platform_catalog_verifications(capability_code,state,verified_at DESC);
CREATE TRIGGER immutable_platform_catalog_verifications BEFORE UPDATE OR DELETE ON platform_catalog_verifications FOR EACH ROW EXECUTE FUNCTION keep_license_history();
