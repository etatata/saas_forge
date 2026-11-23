-- The platform catalog is a set of versioned platform records, not workspace rows.
-- The 0014-0016/0018 tables only ever held test data and are replaced without migrating rows.
DROP TABLE catalog_skill_favorites, catalog_template_favorites, catalog_templates, catalog_skill_controls, catalog_verifications, catalog_skills, catalog_rates, catalog_capabilities;

-- Versions are append-only. They are inserted as draft; the only permitted change is
-- draft -> published with the publisher and time. Every other edit is a new version.
CREATE FUNCTION guard_catalog_version() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='INSERT' THEN
  IF NEW.state<>'draft' THEN RAISE EXCEPTION 'catalog versions are created as drafts'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='DELETE' OR OLD.state<>'draft' OR NEW.state<>'published'
  OR (to_jsonb(NEW)-'state'-'published_at'-'published_by') IS DISTINCT FROM (to_jsonb(OLD)-'state'-'published_at'-'published_by') THEN
  RAISE EXCEPTION 'catalog versions are immutable; publish or add a new version';
 END IF;
 RETURN NEW;
END $$;

-- Stable identities keep their keys; only lifecycle columns move, and counters never go back.
-- status is reserved for the 5.3 disable and emergency-stop flows.
CREATE FUNCTION guard_catalog_identity() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE'
  OR (to_jsonb(NEW)-'status'-'revision'-'latest_version'-'published_version_id'-'updated_at')
   IS DISTINCT FROM (to_jsonb(OLD)-'status'-'revision'-'latest_version'-'published_version_id'-'updated_at')
  OR NEW.revision<OLD.revision OR NEW.latest_version<OLD.latest_version THEN
  RAISE EXCEPTION 'catalog identities keep their keys and history';
 END IF;
 RETURN NEW;
END $$;

-- Capabilities (e.g. video.image_to_video) and their specifications.
CREATE TABLE platform_capabilities (
 id uuid PRIMARY KEY,
 code text NOT NULL UNIQUE CHECK(char_length(code)<=64 AND code ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$'),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled','emergency_stopped')),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 latest_version integer NOT NULL DEFAULT 0 CHECK(latest_version>=0),
 published_version_id uuid,
 published_state text NOT NULL DEFAULT 'published' CHECK(published_state='published'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL
);
CREATE TABLE platform_capability_versions (
 id uuid PRIMARY KEY,
 capability_id uuid NOT NULL REFERENCES platform_capabilities(id),
 version integer NOT NULL CHECK(version>0),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 name text NOT NULL CHECK(char_length(btrim(name)) BETWEEN 1 AND 100),
 spec jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(spec)='object'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),
 published_at timestamptz,
 UNIQUE(capability_id,version),
 UNIQUE(capability_id,id,state),
 CHECK((state='draft' AND published_at IS NULL AND published_by IS NULL) OR (state='published' AND published_at IS NOT NULL AND published_by IS NOT NULL))
);

-- Capability tiers: the priced unit of a capability (Credits are charged per tier, not per model).
CREATE TABLE platform_capability_tiers (
 id uuid PRIMARY KEY,
 capability_id uuid NOT NULL REFERENCES platform_capabilities(id),
 code text NOT NULL CHECK(code ~ '^[a-z][a-z0-9_]{0,31}$'),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled','emergency_stopped')),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 latest_version integer NOT NULL DEFAULT 0 CHECK(latest_version>=0),
 published_version_id uuid,
 published_state text NOT NULL DEFAULT 'published' CHECK(published_state='published'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 UNIQUE(capability_id,code),
 UNIQUE(capability_id,id)
);
CREATE TABLE platform_capability_tier_versions (
 id uuid PRIMARY KEY,
 tier_id uuid NOT NULL REFERENCES platform_capability_tiers(id),
 version integer NOT NULL CHECK(version>0),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 name text NOT NULL CHECK(char_length(btrim(name)) BETWEEN 1 AND 100),
 spec jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(spec)='object'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),
 published_at timestamptz,
 UNIQUE(tier_id,version),
 UNIQUE(tier_id,id,state),
 CHECK((state='draft' AND published_at IS NULL AND published_by IS NULL) OR (state='published' AND published_at IS NOT NULL AND published_by IS NOT NULL))
);

-- A provider model belongs to exactly one tier per assignment; switching stays within the tier.
CREATE TABLE platform_model_tier_assignments (
 id uuid PRIMARY KEY,
 tier_id uuid NOT NULL REFERENCES platform_capability_tiers(id),
 provider text NOT NULL CHECK(provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
 model text NOT NULL CHECK(model ~ '^[A-Za-z0-9][A-Za-z0-9._:/-]{0,99}$'),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled','emergency_stopped')),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 latest_version integer NOT NULL DEFAULT 0 CHECK(latest_version>=0),
 published_version_id uuid,
 published_state text NOT NULL DEFAULT 'published' CHECK(published_state='published'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 UNIQUE(tier_id,provider,model),
 UNIQUE(tier_id,id)
);
CREATE TABLE platform_model_tier_assignment_versions (
 id uuid PRIMARY KEY,
 assignment_id uuid NOT NULL REFERENCES platform_model_tier_assignments(id),
 version integer NOT NULL CHECK(version>0),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 priority integer NOT NULL CHECK(priority BETWEEN 0 AND 1000),
 params jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(params)='object'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),
 published_at timestamptz,
 UNIQUE(assignment_id,version),
 UNIQUE(assignment_id,id,state),
 CHECK((state='draft' AND published_at IS NULL AND published_by IS NULL) OR (state='published' AND published_at IS NOT NULL AND published_by IS NOT NULL))
);

-- Routes pick an assigned model and a logical provider account for a tier. Only the
-- logical account_ref is stored (design D-02); credentials never enter the catalog.
CREATE TABLE platform_routes (
 id uuid PRIMARY KEY,
 capability_id uuid NOT NULL,
 tier_id uuid NOT NULL,
 code text NOT NULL CHECK(code ~ '^[a-z][a-z0-9_-]{0,63}$'),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled','emergency_stopped')),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 latest_version integer NOT NULL DEFAULT 0 CHECK(latest_version>=0),
 published_version_id uuid,
 published_state text NOT NULL DEFAULT 'published' CHECK(published_state='published'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 UNIQUE(tier_id,code),
 UNIQUE(id,tier_id),
 FOREIGN KEY(capability_id,tier_id) REFERENCES platform_capability_tiers(capability_id,id)
);
CREATE TABLE platform_route_versions (
 id uuid PRIMARY KEY,
 route_id uuid NOT NULL,
 version integer NOT NULL CHECK(version>0),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 tier_id uuid NOT NULL,
 assignment_id uuid NOT NULL,
 account_ref text NOT NULL CHECK(account_ref ~ '^[a-z0-9][a-z0-9-]{1,62}$'),
 region text NOT NULL CHECK(region ~ '^[a-z]{2}(-[a-z0-9]+)+$'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),
 published_at timestamptz,
 UNIQUE(route_id,version),
 UNIQUE(route_id,id,state),
 FOREIGN KEY(route_id,tier_id) REFERENCES platform_routes(id,tier_id),
 FOREIGN KEY(tier_id,assignment_id) REFERENCES platform_model_tier_assignments(tier_id,id),
 CHECK((state='draft' AND published_at IS NULL AND published_by IS NULL) OR (state='published' AND published_at IS NOT NULL AND published_by IS NOT NULL))
);

-- One Credits price track per tier; margin checks and publication belong to 5.6.
CREATE TABLE platform_tier_prices (
 id uuid PRIMARY KEY,
 tier_id uuid NOT NULL UNIQUE REFERENCES platform_capability_tiers(id),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled','emergency_stopped')),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 latest_version integer NOT NULL DEFAULT 0 CHECK(latest_version>=0),
 published_version_id uuid,
 published_state text NOT NULL DEFAULT 'published' CHECK(published_state='published'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL
);
CREATE TABLE platform_tier_price_versions (
 id uuid PRIMARY KEY,
 price_id uuid NOT NULL REFERENCES platform_tier_prices(id),
 version integer NOT NULL CHECK(version>0),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 credits_per_unit bigint NOT NULL CHECK(credits_per_unit>0),
 unit text NOT NULL CHECK(unit ~ '^[a-z][a-z_]{0,31}$'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),
 published_at timestamptz,
 UNIQUE(price_id,version),
 UNIQUE(price_id,id,state),
 CHECK((state='draft' AND published_at IS NULL AND published_by IS NULL) OR (state='published' AND published_at IS NOT NULL AND published_by IS NOT NULL))
);

-- Skills: copy per locale, input requirements, confirmation nodes and a registered workflow key.
CREATE TABLE platform_skills (
 id uuid PRIMARY KEY,
 code text NOT NULL UNIQUE CHECK(code ~ '^[a-z][a-z0-9_]{1,63}$'),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled','emergency_stopped')),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 latest_version integer NOT NULL DEFAULT 0 CHECK(latest_version>=0),
 published_version_id uuid,
 published_state text NOT NULL DEFAULT 'published' CHECK(published_state='published'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL
);
CREATE INDEX platform_skills_listing ON platform_skills(updated_at DESC,id DESC);
CREATE TABLE platform_skill_versions (
 id uuid PRIMARY KEY,
 skill_id uuid NOT NULL REFERENCES platform_skills(id),
 version integer NOT NULL CHECK(version>0),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 workflow text CHECK(workflow ~ '^[a-z][a-z0-9_]{0,63}$'),
 display jsonb NOT NULL CHECK(jsonb_typeof(display)='object'),
 inputs jsonb NOT NULL CHECK(jsonb_typeof(inputs)='array'),
 confirmations jsonb NOT NULL CHECK(jsonb_typeof(confirmations)='array'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),
 published_at timestamptz,
 UNIQUE(skill_id,version),
 UNIQUE(skill_id,id,state),
 CHECK((state='draft' AND published_at IS NULL AND published_by IS NULL) OR (state='published' AND published_at IS NOT NULL AND published_by IS NOT NULL))
);
CREATE TABLE platform_skill_version_capabilities (
 skill_version_id uuid NOT NULL REFERENCES platform_skill_versions(id),
 capability_id uuid NOT NULL REFERENCES platform_capabilities(id),
 position smallint NOT NULL CHECK(position>=0),
 PRIMARY KEY(skill_version_id,capability_id),
 UNIQUE(skill_version_id,position)
);
CREATE FUNCTION guard_skill_version_capability() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP<>'INSERT' OR (SELECT state FROM platform_skill_versions WHERE id=NEW.skill_version_id)<>'draft' THEN
  RAISE EXCEPTION 'skill version capabilities are fixed once written';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guarded_platform_skill_version_capabilities BEFORE INSERT OR UPDATE OR DELETE ON platform_skill_version_capabilities FOR EACH ROW EXECUTE FUNCTION guard_skill_version_capability();

-- Templates bind an exact published skill version; the constant state column makes the
-- foreign key reject draft skill versions.
CREATE TABLE platform_templates (
 id uuid PRIMARY KEY,
 code text NOT NULL UNIQUE CHECK(code ~ '^[a-z][a-z0-9_]{1,63}$'),
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','disabled','emergency_stopped')),
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 latest_version integer NOT NULL DEFAULT 0 CHECK(latest_version>=0),
 published_version_id uuid,
 published_state text NOT NULL DEFAULT 'published' CHECK(published_state='published'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL
);
CREATE TABLE platform_template_versions (
 id uuid PRIMARY KEY,
 template_id uuid NOT NULL REFERENCES platform_templates(id),
 version integer NOT NULL CHECK(version>0),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 title jsonb NOT NULL CHECK(jsonb_typeof(title)='object'),
 skill_id uuid NOT NULL,
 skill_version_id uuid NOT NULL,
 skill_version_state text NOT NULL DEFAULT 'published' CHECK(skill_version_state='published'),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),
 published_at timestamptz,
 UNIQUE(template_id,version),
 UNIQUE(template_id,id,state),
 FOREIGN KEY(skill_id,skill_version_id,skill_version_state) REFERENCES platform_skill_versions(skill_id,id,state),
 CHECK((state='draft' AND published_at IS NULL AND published_by IS NULL) OR (state='published' AND published_at IS NOT NULL AND published_by IS NOT NULL))
);

-- The current pointer of every identity may only name one of its own published versions.
ALTER TABLE platform_capabilities ADD FOREIGN KEY(id,published_version_id,published_state) REFERENCES platform_capability_versions(capability_id,id,state);
ALTER TABLE platform_capability_tiers ADD FOREIGN KEY(id,published_version_id,published_state) REFERENCES platform_capability_tier_versions(tier_id,id,state);
ALTER TABLE platform_model_tier_assignments ADD FOREIGN KEY(id,published_version_id,published_state) REFERENCES platform_model_tier_assignment_versions(assignment_id,id,state);
ALTER TABLE platform_routes ADD FOREIGN KEY(id,published_version_id,published_state) REFERENCES platform_route_versions(route_id,id,state);
ALTER TABLE platform_tier_prices ADD FOREIGN KEY(id,published_version_id,published_state) REFERENCES platform_tier_price_versions(price_id,id,state);
ALTER TABLE platform_skills ADD FOREIGN KEY(id,published_version_id,published_state) REFERENCES platform_skill_versions(skill_id,id,state);
ALTER TABLE platform_templates ADD FOREIGN KEY(id,published_version_id,published_state) REFERENCES platform_template_versions(template_id,id,state);

CREATE TRIGGER guarded_platform_capabilities BEFORE UPDATE OR DELETE ON platform_capabilities FOR EACH ROW EXECUTE FUNCTION guard_catalog_identity();
CREATE TRIGGER guarded_platform_capability_tiers BEFORE UPDATE OR DELETE ON platform_capability_tiers FOR EACH ROW EXECUTE FUNCTION guard_catalog_identity();
CREATE TRIGGER guarded_platform_model_tier_assignments BEFORE UPDATE OR DELETE ON platform_model_tier_assignments FOR EACH ROW EXECUTE FUNCTION guard_catalog_identity();
CREATE TRIGGER guarded_platform_routes BEFORE UPDATE OR DELETE ON platform_routes FOR EACH ROW EXECUTE FUNCTION guard_catalog_identity();
CREATE TRIGGER guarded_platform_tier_prices BEFORE UPDATE OR DELETE ON platform_tier_prices FOR EACH ROW EXECUTE FUNCTION guard_catalog_identity();
CREATE TRIGGER guarded_platform_skills BEFORE UPDATE OR DELETE ON platform_skills FOR EACH ROW EXECUTE FUNCTION guard_catalog_identity();
CREATE TRIGGER guarded_platform_templates BEFORE UPDATE OR DELETE ON platform_templates FOR EACH ROW EXECUTE FUNCTION guard_catalog_identity();

CREATE TRIGGER guarded_platform_capability_versions BEFORE INSERT OR UPDATE OR DELETE ON platform_capability_versions FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();
CREATE TRIGGER guarded_platform_capability_tier_versions BEFORE INSERT OR UPDATE OR DELETE ON platform_capability_tier_versions FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();
CREATE TRIGGER guarded_platform_model_tier_assignment_versions BEFORE INSERT OR UPDATE OR DELETE ON platform_model_tier_assignment_versions FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();
CREATE TRIGGER guarded_platform_route_versions BEFORE INSERT OR UPDATE OR DELETE ON platform_route_versions FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();
CREATE TRIGGER guarded_platform_tier_price_versions BEFORE INSERT OR UPDATE OR DELETE ON platform_tier_price_versions FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();
CREATE TRIGGER guarded_platform_skill_versions BEFORE INSERT OR UPDATE OR DELETE ON platform_skill_versions FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();
CREATE TRIGGER guarded_platform_template_versions BEFORE INSERT OR UPDATE OR DELETE ON platform_template_versions FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();

-- Publication history: operator, time and before/after versions, never rewritten.
CREATE TABLE platform_catalog_publications (
 id uuid PRIMARY KEY,
 object_kind text NOT NULL CHECK(object_kind IN ('skill','template','capability','capability_tier','model_tier_assignment','route','tier_price')),
 object_id uuid NOT NULL,
 from_version_id uuid,
 from_version integer,
 to_version_id uuid NOT NULL,
 to_version integer NOT NULL CHECK(to_version>0),
 published_by uuid NOT NULL REFERENCES admin_users(id),
 published_at timestamptz NOT NULL,
 CHECK((from_version_id IS NULL)=(from_version IS NULL)),
 CHECK(from_version IS NULL OR from_version<to_version)
);
CREATE INDEX platform_catalog_publications_object ON platform_catalog_publications(object_kind,object_id,published_at DESC);
CREATE TRIGGER immutable_platform_catalog_publications BEFORE UPDATE OR DELETE ON platform_catalog_publications FOR EACH ROW EXECUTE FUNCTION keep_license_history();

-- Merchant favorites point at stable platform identities; reads resolve the current published version.
CREATE TABLE merchant_skill_favorites (
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 skill_id uuid NOT NULL REFERENCES platform_skills(id),
 created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,user_id,skill_id)
);
CREATE TABLE merchant_template_favorites (
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 template_id uuid NOT NULL REFERENCES platform_templates(id),
 created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,user_id,template_id)
);
