CREATE TABLE billing_marketing_budgets (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 video_task_id uuid NOT NULL,
 base_unit_id uuid NOT NULL,
 source_revision bigint NOT NULL CHECK(source_revision>0),
 source_digest text NOT NULL CHECK(source_digest ~ '^[a-f0-9]{64}$'),
 revision bigint NOT NULL CHECK(revision>0),
 max_credits bigint NOT NULL CHECK(max_credits>0),
 document jsonb NOT NULL,
 UNIQUE(workspace_id,video_task_id),
 UNIQUE(workspace_id,id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id),
 FOREIGN KEY(workspace_id,video_task_id) REFERENCES creation_video_tasks(workspace_id,id),
 FOREIGN KEY(workspace_id,base_unit_id) REFERENCES billing_units(workspace_id,id),
 CHECK(document->>'id'=id::text AND document->>'workspaceId'=workspace_id::text AND document->>'projectId'=project_id::text AND document->>'videoTaskId'=video_task_id::text AND document->>'baseUnitId'=base_unit_id::text AND document->>'sourceRevision'=source_revision::text AND document->>'sourceDigest'=source_digest AND document->>'revision'=revision::text AND document->>'maxCredits'=max_credits::text)
);
CREATE TABLE billing_marketing_grants (
 workspace_id uuid NOT NULL,
 budget_id uuid NOT NULL,
 unit_id uuid NOT NULL,
 credits bigint NOT NULL CHECK(credits>0),
 PRIMARY KEY(workspace_id,budget_id,unit_id),
 UNIQUE(workspace_id,unit_id),
 FOREIGN KEY(workspace_id,budget_id) REFERENCES billing_marketing_budgets(workspace_id,id),
 FOREIGN KEY(workspace_id,unit_id) REFERENCES billing_units(workspace_id,id)
);
CREATE FUNCTION billing_marketing_budget_complete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM billing_marketing_grants g WHERE g.workspace_id=NEW.workspace_id AND g.budget_id=NEW.id AND g.unit_id=NEW.base_unit_id)
 OR NEW.max_credits<>(SELECT COALESCE(sum(g.credits),0) FROM billing_marketing_grants g WHERE g.workspace_id=NEW.workspace_id AND g.budget_id=NEW.id)
 OR EXISTS(SELECT 1 FROM billing_marketing_grants g JOIN billing_units u ON u.workspace_id=g.workspace_id AND u.id=g.unit_id WHERE g.workspace_id=NEW.workspace_id AND g.budget_id=NEW.id AND (u.quote_status<>'confirmed' OR u.quote_snapshot->>'projectRef'<>NEW.project_id::text OR (u.quote_snapshot->>'maxCredits')::bigint<>g.credits)) THEN RAISE EXCEPTION 'MARKETING_BUDGET_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_marketing_budget_complete AFTER INSERT OR UPDATE ON billing_marketing_budgets DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_marketing_budget_complete();
CREATE FUNCTION billing_marketing_budget_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP IN ('DELETE','TRUNCATE') THEN RAISE EXCEPTION 'MARKETING_BUDGET_IMMUTABLE'; END IF;
 IF NEW.id<>OLD.id OR NEW.workspace_id<>OLD.workspace_id OR NEW.project_id<>OLD.project_id OR NEW.video_task_id<>OLD.video_task_id OR NEW.base_unit_id<>OLD.base_unit_id OR NEW.revision<>OLD.revision+1 OR NEW.max_credits<OLD.max_credits OR NEW.document->'parameterSnapshot' IS DISTINCT FROM OLD.document->'parameterSnapshot' THEN RAISE EXCEPTION 'MARKETING_BUDGET_IMMUTABLE'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_marketing_budget_guard BEFORE UPDATE OR DELETE ON billing_marketing_budgets FOR EACH ROW EXECUTE FUNCTION billing_marketing_budget_guard();
CREATE TRIGGER billing_marketing_grant_guard BEFORE UPDATE OR DELETE ON billing_marketing_grants FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();

CREATE TRIGGER billing_marketing_grant_no_truncate BEFORE TRUNCATE ON billing_marketing_grants FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
