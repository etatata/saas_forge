-- New member-confirmation settings, independent of wallet and period use.
-- History survives membership removal/rejoining; no old confirmation is inferred.
CREATE TABLE billing_member_fee_limit_versions (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 revision bigint NOT NULL CHECK(revision>0),
 previous_id uuid,
 previous_single bigint CHECK(previous_single>=0),
 previous_monthly bigint CHECK(previous_monthly>=0),
 single_limit bigint CHECK(single_limit>=0),
 monthly_limit bigint CHECK(monthly_limit>=0),
 member_revision bigint NOT NULL CHECK(member_revision>=0),
 action_id uuid NOT NULL,
 reason text NOT NULL CHECK(length(reason) BETWEEN 1 AND 500 AND reason=btrim(reason)),
 recorded_at timestamptz NOT NULL,
 document jsonb NOT NULL,
 UNIQUE(workspace_id,user_id,revision),
 UNIQUE(workspace_id,user_id,id),
 UNIQUE(workspace_id,user_id,revision,id),
 UNIQUE(workspace_id,actor_id,action_id),
 FOREIGN KEY(workspace_id,user_id,previous_id) REFERENCES billing_member_fee_limit_versions(workspace_id,user_id,id),
 CHECK(COALESCE(document->>'ID'=id::text AND document->>'WorkspaceID'=workspace_id::text AND document->>'UserID'=user_id::text
 AND document->>'ActorID'=actor_id::text AND (document->>'Revision')::bigint=revision
 AND document->>'PreviousID'=COALESCE(previous_id::text,'')
 AND (document->>'PreviousSingle')::bigint IS NOT DISTINCT FROM previous_single
 AND (document->>'PreviousMonthly')::bigint IS NOT DISTINCT FROM previous_monthly
 AND document->'Command'->>'WorkspaceID'=workspace_id::text AND document->'Command'->>'UserID'=user_id::text
 AND document->'Command'->>'ActionID'=action_id::text AND (document->'Command'->>'ExpectedRevision')::bigint=revision-1
 AND (document->'Command'->>'ExpectedMemberRevision')::bigint=member_revision
 AND (document->'Command'->>'Single')::bigint IS NOT DISTINCT FROM single_limit
 AND (document->'Command'->>'Monthly')::bigint IS NOT DISTINCT FROM monthly_limit
 AND document->'Command'->>'Reason'=reason AND (document->>'RecordedAt')::timestamptz=recorded_at,false))
);
CREATE TABLE billing_member_fee_limit_heads (
 workspace_id uuid NOT NULL REFERENCES workspaces(id),user_id uuid NOT NULL REFERENCES merchant_users(id),
 revision bigint NOT NULL CHECK(revision>0),receipt_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,user_id),
 FOREIGN KEY(workspace_id,user_id,revision,receipt_id) REFERENCES billing_member_fee_limit_versions(workspace_id,user_id,revision,id)
);
CREATE FUNCTION billing_validate_member_fee_limit() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE prior billing_member_fee_limit_versions;
BEGIN
 SELECT v.* INTO prior FROM billing_member_fee_limit_heads h JOIN billing_member_fee_limit_versions v ON v.id=h.receipt_id
 WHERE h.workspace_id=NEW.workspace_id AND h.user_id=NEW.user_id;
 IF NEW.revision<>COALESCE(prior.revision,0)+1 OR NEW.previous_id IS DISTINCT FROM prior.id
 OR NEW.previous_single IS DISTINCT FROM prior.single_limit OR NEW.previous_monthly IS DISTINCT FROM prior.monthly_limit
 THEN RAISE EXCEPTION 'MEMBER_FEE_LIMIT_PREVIOUS_MISMATCH'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_member_fee_limit_sequence BEFORE INSERT ON billing_member_fee_limit_versions FOR EACH ROW EXECUTE FUNCTION billing_validate_member_fee_limit();
CREATE FUNCTION billing_validate_member_fee_head() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP IN ('DELETE','TRUNCATE') THEN RAISE EXCEPTION 'MEMBER_FEE_LIMIT_HEAD_IMMUTABLE'; END IF;
 IF TG_OP='INSERT' THEN
  IF NEW.revision<>1 THEN RAISE EXCEPTION 'MEMBER_FEE_LIMIT_INITIAL_HEAD'; END IF;
 ELSIF NEW.workspace_id IS DISTINCT FROM OLD.workspace_id OR NEW.user_id IS DISTINCT FROM OLD.user_id OR NEW.revision<>OLD.revision+1 THEN
  RAISE EXCEPTION 'MEMBER_FEE_LIMIT_HEAD_SEQUENCE';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_member_fee_head_sequence BEFORE INSERT OR UPDATE OR DELETE ON billing_member_fee_limit_heads FOR EACH ROW EXECUTE FUNCTION billing_validate_member_fee_head();
CREATE TRIGGER billing_member_fee_head_no_truncate BEFORE TRUNCATE ON billing_member_fee_limit_heads FOR EACH STATEMENT EXECUTE FUNCTION billing_validate_member_fee_head();
CREATE FUNCTION billing_member_fee_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM billing_member_fee_limit_heads h WHERE h.workspace_id=NEW.workspace_id AND h.user_id=NEW.user_id AND h.revision>=NEW.revision)
 THEN RAISE EXCEPTION 'MEMBER_FEE_LIMIT_HEAD_MISSING'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_member_fee_complete AFTER INSERT ON billing_member_fee_limit_versions DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_member_fee_complete();
CREATE TRIGGER billing_member_fee_immutable BEFORE UPDATE OR DELETE ON billing_member_fee_limit_versions FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_member_fee_no_truncate BEFORE TRUNCATE ON billing_member_fee_limit_versions FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
