-- A release binds exact draft versions of the existing catalog objects. Their
-- version tables remain the source of capability, model, route and price values.
CREATE TABLE platform_tier_releases (
 id uuid PRIMARY KEY,
 capability_id uuid NOT NULL REFERENCES platform_capabilities(id),
 capability_version_id uuid NOT NULL REFERENCES platform_capability_versions(id),
 capability_revision bigint NOT NULL,
 tier_id uuid NOT NULL REFERENCES platform_capability_tiers(id),
 tier_version_id uuid NOT NULL UNIQUE REFERENCES platform_capability_tier_versions(id),
 price_version_id uuid NOT NULL UNIQUE REFERENCES platform_tier_price_versions(id),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),
 published_at timestamptz,
 CHECK((state='draft' AND published_by IS NULL AND published_at IS NULL) OR (state='published' AND published_by IS NOT NULL AND published_at IS NOT NULL))
);
CREATE INDEX platform_tier_releases_tier ON platform_tier_releases(tier_id,created_at DESC,id DESC);
CREATE TRIGGER guarded_platform_tier_releases BEFORE INSERT OR UPDATE OR DELETE ON platform_tier_releases FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();
CREATE TABLE platform_tier_release_models (
 release_id uuid NOT NULL REFERENCES platform_tier_releases(id),
 assignment_version_id uuid NOT NULL REFERENCES platform_model_tier_assignment_versions(id),
 route_version_id uuid NOT NULL REFERENCES platform_route_versions(id),
 verification_id uuid REFERENCES platform_catalog_verifications(id),
 PRIMARY KEY(release_id,assignment_version_id),
 UNIQUE(release_id,route_version_id)
);
CREATE FUNCTION guard_tier_release_model() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP<>'INSERT' OR (SELECT state FROM platform_tier_releases WHERE id=NEW.release_id)<>'draft' THEN RAISE EXCEPTION 'release model membership is immutable'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guarded_platform_tier_release_models BEFORE INSERT OR UPDATE OR DELETE ON platform_tier_release_models FOR EACH ROW EXECUTE FUNCTION guard_tier_release_model();

-- Financial publication inputs. Payment orders and delivery stay in task11.1;
-- these exact versions supply the net per-Credit revenue for the margin gate.
CREATE TABLE platform_package_price_versions (
 id uuid PRIMARY KEY,
 base_version integer NOT NULL CHECK(base_version>=0),
 package_code text NOT NULL CHECK(package_code ~ '^[a-z][a-z0-9_]{1,63}$'),
 version integer NOT NULL CHECK(version>0),
 currency text NOT NULL CHECK(currency IN ('CNY','USD')),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 credits bigint NOT NULL CHECK(credits>0),
 cny_exchange_rate numeric(36,18) NOT NULL CHECK(cny_exchange_rate>0),
 channel_fee_ratio numeric(36,18) NOT NULL CHECK(channel_fee_ratio>=0 AND channel_fee_ratio<1),
 financial_evidence_ref text NOT NULL CHECK(char_length(btrim(financial_evidence_ref)) BETWEEN 1 AND 255),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 created_by uuid NOT NULL REFERENCES admin_users(id),created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),published_at timestamptz,
 UNIQUE(package_code,currency,version),
 CHECK(currency<>'CNY' OR cny_exchange_rate=1),
 CHECK((state='draft' AND published_by IS NULL AND published_at IS NULL) OR (state='published' AND published_by IS NOT NULL AND published_at IS NOT NULL))
);
CREATE TRIGGER guarded_platform_package_price_versions BEFORE INSERT OR UPDATE OR DELETE ON platform_package_price_versions FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();
