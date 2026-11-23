-- 原型草稿保持原 JSON；新格式的正文与一般元数据分开并由 creation 加密。
ALTER TABLE creative_drafts ADD COLUMN schema_version integer NOT NULL DEFAULT 0
 CHECK(schema_version IN (0,1));
CREATE INDEX creative_drafts_recent ON creative_drafts(workspace_id,user_id,updated_at DESC,id DESC);
CREATE TABLE creative_draft_bodies (
 workspace_id uuid NOT NULL,
 user_id uuid NOT NULL,
 id text NOT NULL,
 body_ciphertext bytea NOT NULL,
 PRIMARY KEY(workspace_id,user_id,id),
 FOREIGN KEY(workspace_id,user_id,id) REFERENCES creative_drafts(workspace_id,user_id,id)
);
