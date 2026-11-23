ALTER TABLE creation_stage_outputs ADD CONSTRAINT creation_stage_document_source UNIQUE(workspace_id,id,project_id,kind);
ALTER TABLE creation_stage_publications ADD CONSTRAINT creation_stage_consumption_source UNIQUE(workspace_id,job_id,output_id,result_id);
CREATE TABLE creation_stage_consumptions (
 workspace_id uuid NOT NULL,
 job_id uuid NOT NULL,
 output_id uuid NOT NULL,
 result_id uuid NOT NULL,
 consumed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,output_id),
 FOREIGN KEY(workspace_id,job_id,output_id,result_id) REFERENCES creation_stage_publications(workspace_id,job_id,output_id,result_id)
);
CREATE TABLE creation_generated_document_origins (
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 document_id uuid NOT NULL,
 script_output_id uuid NOT NULL,
 source_kind text NOT NULL DEFAULT 'script' CHECK(source_kind='script'),
 PRIMARY KEY(workspace_id,document_id),
 UNIQUE(workspace_id,script_output_id),
 FOREIGN KEY(workspace_id,project_id,document_id) REFERENCES creation_storyboard_documents(workspace_id,project_id,id),
 FOREIGN KEY(workspace_id,script_output_id,project_id,source_kind) REFERENCES creation_stage_outputs(workspace_id,id,project_id,kind)
);
CREATE TRIGGER creation_stage_consumption_immutable BEFORE UPDATE OR DELETE ON creation_stage_consumptions FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_stage_consumption_no_truncate BEFORE TRUNCATE ON creation_stage_consumptions FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_generated_document_origin_immutable BEFORE UPDATE OR DELETE ON creation_generated_document_origins FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_generated_document_origin_no_truncate BEFORE TRUNCATE ON creation_generated_document_origins FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
