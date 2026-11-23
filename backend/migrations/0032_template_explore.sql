ALTER TABLE platform_template_versions
 ADD CONSTRAINT platform_template_version_identity UNIQUE(template_id,id),
 ADD COLUMN category text NOT NULL DEFAULT 'template' CHECK(category IN ('template','example','hot')),
 ADD COLUMN hot_from timestamptz,
 ADD COLUMN hot_until timestamptz,
 ADD CONSTRAINT template_hot_window_check CHECK((category='hot' AND hot_from IS NOT NULL AND hot_until IS NOT NULL AND hot_until>hot_from) OR (category<>'hot' AND hot_from IS NULL AND hot_until IS NULL));

CREATE TABLE merchant_explore_actions (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 template_id uuid NOT NULL REFERENCES platform_templates(id),
 source_version_id uuid NOT NULL,
 applied_skill_version_id uuid NOT NULL,
 action text NOT NULL CHECK(action IN ('template','reference')),
 created_at timestamptz NOT NULL,
 FOREIGN KEY(template_id,source_version_id) REFERENCES platform_template_versions(template_id,id)
);
CREATE INDEX merchant_explore_actions_user ON merchant_explore_actions(workspace_id,user_id,created_at DESC,id DESC);
