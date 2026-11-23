-- Append only: an observed response never erases the consumed POST permit.
CREATE TABLE ai_submission_observations (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 sequence bigint NOT NULL CHECK(sequence>0),
 state text NOT NULL CHECK(state IN ('submitting','unknown','accepted','succeeded','rejected','failed')),
 external_id text NOT NULL CHECK(external_id='' OR external_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$'),
 request_id text NOT NULL CHECK(request_id='' OR request_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$'),
 observed_at timestamptz NOT NULL,
 UNIQUE(workspace_id,attempt_id,sequence),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_attempts(workspace_id,id),
 CHECK((sequence=1 AND ((state='submitting' AND external_id='' AND request_id='') OR (state IN ('accepted','succeeded','failed') AND external_id<>''))) OR (sequence>1 AND state<>'submitting')),
 CHECK(state NOT IN ('accepted','succeeded') OR external_id<>'')
);
CREATE TRIGGER ai_submission_immutable BEFORE UPDATE OR DELETE ON ai_submission_observations FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_submission_no_truncate BEFORE TRUNCATE ON ai_submission_observations FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();

CREATE FUNCTION ai_submission_transition_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE prior ai_submission_observations;
BEGIN
 PERFORM 1 FROM ai_attempts WHERE workspace_id=NEW.workspace_id AND id=NEW.attempt_id FOR UPDATE;
 SELECT * INTO prior FROM ai_submission_observations WHERE workspace_id=NEW.workspace_id AND attempt_id=NEW.attempt_id ORDER BY sequence DESC LIMIT 1;
 IF NOT FOUND THEN
  IF NEW.sequence<>1 OR NOT ((NEW.state='submitting' AND NOT EXISTS(SELECT 1 FROM ai_attempt_external_ids WHERE workspace_id=NEW.workspace_id AND attempt_id=NEW.attempt_id)) OR (NEW.state IN ('accepted','succeeded','failed') AND NEW.external_id<>'')) THEN RAISE EXCEPTION 'AI_SUBMISSION_TRANSITION_INVALID'; END IF;
 ELSE
  IF NEW.sequence<>prior.sequence+1 OR NEW.observed_at<prior.observed_at OR
    (prior.external_id<>'' AND NEW.external_id<>prior.external_id) OR
    NOT ((prior.state='submitting' AND NEW.state IN ('unknown','accepted','succeeded','rejected','failed')) OR
         (prior.state='unknown' AND (NEW.state IN ('unknown','accepted') OR (NEW.external_id<>'' AND NEW.state IN ('succeeded','failed')))) OR
         (prior.state='accepted' AND NEW.state IN ('unknown','accepted','succeeded','failed'))) THEN
   RAISE EXCEPTION 'AI_SUBMISSION_TRANSITION_INVALID';
  END IF;
 END IF;
 IF NEW.external_id<>'' AND NOT EXISTS(SELECT 1 FROM ai_attempt_external_ids WHERE workspace_id=NEW.workspace_id AND attempt_id=NEW.attempt_id AND external_id=NEW.external_id) THEN
  RAISE EXCEPTION 'AI_SUBMISSION_EXTERNAL_ID_MISMATCH';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_submission_transition BEFORE INSERT ON ai_submission_observations FOR EACH ROW EXECUTE FUNCTION ai_submission_transition_guard();
