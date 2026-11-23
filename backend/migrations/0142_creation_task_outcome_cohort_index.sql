-- The workspace list already has a workspace-first creation index.
-- Admin cohort summaries also scan across workspaces by creation time.
CREATE INDEX creation_tasks_outcome_cohort ON creation_video_tasks(created_at)
 WHERE kind IN ('single','variant');
