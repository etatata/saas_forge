-- Expose release identity and frozen timing without the snapshot body.
CREATE VIEW workflow_task_storyboard_sources AS
SELECT r.id,r.workspace_id,r.project_id,r.video_task_id,r.run_id,r.job_id,r.document_revision,
       r.created_at AS occurred_at,COALESCE(t.recorded_at,r.created_at) AS recorded_at,
       jsonb_build_object(
           'shots',COALESCE((
               SELECT jsonb_agg(jsonb_build_object(
                   'id',item->>'id','startMs',item->>'startMs','endMs',item->>'endMs'
               ) ORDER BY position)
               FROM jsonb_array_elements(NULLIF(r.snapshot#>'{content,shots}','null'::jsonb)) WITH ORDINALITY AS s(item,position)
           ),'[]'::jsonb),
           'audioTracks',COALESCE((
               SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
                   'id',item->>'id','startMs',item->>'startMs','endMs',item->>'endMs',
                   'offsetMs',item->>'offsetMs','role',NULLIF(item->>'role','')
               )) ORDER BY position)
               FROM jsonb_array_elements(NULLIF(r.snapshot#>'{content,audioTracks}','null'::jsonb)) WITH ORDINALITY AS a(item,position)
           ),'[]'::jsonb)
       ) AS storyboard
FROM workflow_storyboard_releases r
LEFT JOIN workflow_job_timing_events t ON t.workspace_id=r.workspace_id AND t.run_id=r.run_id
 AND t.job_id=r.job_id AND t.kind='registered';
