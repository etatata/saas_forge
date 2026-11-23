-- Earlier observations have no proven registration or transport times.
ALTER TABLE ai_attempt_evidence
 ADD COLUMN recorded_at timestamptz,
 ADD COLUMN transport_call_id uuid,
 ADD COLUMN transport_started_at timestamptz,
 ADD COLUMN transport_finished_at timestamptz,
 ADD COLUMN provider_wait_state text NOT NULL DEFAULT '' CHECK(provider_wait_state IN ('','pending','terminal','unproven')),
 ADD CONSTRAINT ai_provider_timing_observation CHECK(
  (transport_started_at IS NULL AND transport_finished_at IS NULL AND provider_wait_state=''
   AND (transport_call_id IS NULL OR direction='request' OR (direction IN ('poll','retrieval') AND transport_state='prepared'))) OR
  (transport_call_id IS NOT NULL AND transport_started_at IS NOT NULL AND transport_finished_at IS NOT NULL AND transport_finished_at>=transport_started_at
   AND transport_state IN ('response_received','transport_failed') AND direction IN ('response','poll','retrieval')
   AND (provider_wait_state='' OR direction='response' OR (direction='poll' AND provider_wait_state='terminal'))
   AND (provider_wait_state<>'terminal' OR transport_state='response_received')
   AND (provider_wait_state<>'unproven' OR transport_state='transport_failed'))
 );
ALTER TABLE ai_attempt_evidence ALTER COLUMN recorded_at SET DEFAULT clock_timestamp();
CREATE UNIQUE INDEX ai_provider_transport_boundary ON ai_attempt_evidence(workspace_id,attempt_id,transport_call_id,(transport_started_at IS NOT NULL))
 WHERE transport_call_id IS NOT NULL;

ALTER TABLE ai_submission_observations ADD COLUMN recorded_at timestamptz;
ALTER TABLE ai_submission_observations ALTER COLUMN recorded_at SET DEFAULT clock_timestamp();
