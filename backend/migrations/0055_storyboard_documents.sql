-- Preserve legacy per-account creative_storyboards unchanged.
CREATE TABLE creation_storyboard_documents (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 document jsonb NOT NULL CHECK(jsonb_typeof(document)='object'),
 updated_by uuid NOT NULL REFERENCES merchant_users(id),
 UNIQUE(workspace_id,project_id),
 UNIQUE(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id),
 CHECK(document->>'id'=id::text AND document->>'workspaceId'=workspace_id::text AND document->>'projectId'=project_id::text AND document->>'revision'=revision::text)
);
CREATE TABLE creation_storyboard_versions (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 document_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 document jsonb NOT NULL,
 PRIMARY KEY(workspace_id,project_id,revision),
 FOREIGN KEY(workspace_id,project_id,document_id) REFERENCES creation_storyboard_documents(workspace_id,project_id,id),
 CHECK(document->>'id'=document_id::text AND document->>'workspaceId'=workspace_id::text AND document->>'projectId'=project_id::text AND document->>'revision'=revision::text)
);
CREATE FUNCTION creation_storyboard_history_guard() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP IN ('DELETE','TRUNCATE') THEN RAISE EXCEPTION 'STORYBOARD_HISTORY_IMMUTABLE'; END IF;
 IF (to_jsonb(NEW)-'document') IS DISTINCT FROM (to_jsonb(OLD)-'document')
 OR (NEW.document-'confirmed'-'updatedAt') IS DISTINCT FROM (OLD.document-'confirmed'-'updatedAt')
 OR OLD.document->>'confirmed'<>'false' OR NEW.document->>'confirmed'<>'true' THEN
  RAISE EXCEPTION 'STORYBOARD_HISTORY_IMMUTABLE';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER creation_storyboard_history_guard BEFORE UPDATE OR DELETE ON creation_storyboard_versions FOR EACH ROW EXECUTE FUNCTION creation_storyboard_history_guard();
CREATE TRIGGER creation_storyboard_history_truncate BEFORE TRUNCATE ON creation_storyboard_versions FOR EACH STATEMENT EXECUTE FUNCTION creation_storyboard_history_guard();
CREATE FUNCTION creation_storyboard_head_complete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM creation_storyboard_versions v WHERE v.workspace_id=NEW.workspace_id AND v.project_id=NEW.project_id AND v.revision=NEW.revision AND v.document=NEW.document) THEN
 RAISE EXCEPTION 'STORYBOARD_VERSION_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER creation_storyboard_head_complete AFTER INSERT OR UPDATE ON creation_storyboard_documents DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION creation_storyboard_head_complete();
