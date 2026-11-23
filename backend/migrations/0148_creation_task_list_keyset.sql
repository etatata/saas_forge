-- Extend the existing global cohort index with the list's stable tie-breaker.
CREATE INDEX creation_tasks_outcome_keyset ON creation_video_tasks(created_at DESC,id DESC)
 WHERE kind IN ('single','variant');
DROP INDEX creation_tasks_outcome_cohort;
