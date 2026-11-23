-- Operational intent and audit facts. Posting remains billing-owned.
CREATE TABLE ops_credit_requests (
 id uuid PRIMARY KEY,
 business_ref text NOT NULL UNIQUE CHECK(business_ref ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 kind text NOT NULL CHECK(kind IN ('trial','compensation','adjustment')),
 credits bigint NOT NULL CHECK(credits>0),
 reason text NOT NULL CHECK(length(reason) BETWEEN 1 AND 500 AND reason=btrim(reason)),
 evidence_ref text NOT NULL CHECK(evidence_ref ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,255}$'),
 actor_id uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 document jsonb NOT NULL,
 UNIQUE(workspace_id,id),
 CHECK(COALESCE(document->>'id'=id::text AND document->>'actorId'=actor_id::text AND (document->>'createdAt')::timestamptz=created_at
 AND document->'input'->>'workspaceId'=workspace_id::text AND document->'input'->>'businessRef'=business_ref
 AND document->'input'->>'kind'=kind AND (document->'input'->>'credits')::bigint=credits
 AND document->'input'->>'reason'=reason AND document->'input'->>'evidenceRef'=evidence_ref,false))
);
CREATE INDEX ops_credit_request_workspace_period ON ops_credit_requests(workspace_id,created_at DESC,id);
CREATE FUNCTION ops_forbid_audit_mutation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'OPS_AUDIT_IMMUTABLE'; END $$;
CREATE TRIGGER ops_credit_request_immutable BEFORE UPDATE OR DELETE ON ops_credit_requests FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_credit_request_no_truncate BEFORE TRUNCATE ON ops_credit_requests FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();
-- No request is committed without its completed result audit. The receipt table
-- follows in 0076; migrations complete before a producer can register this path.
CREATE FUNCTION ops_credit_request_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM ops_credit_receipts WHERE request_id=NEW.id AND workspace_id=NEW.workspace_id)
 THEN RAISE EXCEPTION 'OPS_CREDIT_RECEIPT_MISSING'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER ops_credit_request_complete AFTER INSERT ON ops_credit_requests DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ops_credit_request_complete();
