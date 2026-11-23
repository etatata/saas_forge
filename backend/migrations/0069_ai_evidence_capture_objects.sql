-- M1 contains only whitelisted safe metadata; sensitive body state stays no_body.
ALTER TABLE ai_attempt_evidence ADD UNIQUE(workspace_id,attempt_id,id);
CREATE TABLE ai_evidence_captures (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 evidence_id uuid NOT NULL,
 state text NOT NULL CHECK(state IN ('complete','truncated','too_large','capture_failed')),
 reason text NOT NULL,
 key_id text NOT NULL CHECK(key_id ~ '^[a-z0-9][a-z0-9-]{1,62}$'),
 original_bytes integer NOT NULL CHECK(original_bytes BETWEEN 2 AND 65536),
 stored_bytes integer NOT NULL CHECK(stored_bytes BETWEEN 0 AND 65536),
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 segment_count integer NOT NULL CHECK(segment_count BETWEEN 0 AND 65536),
 FOREIGN KEY(workspace_id,attempt_id,evidence_id) REFERENCES ai_attempt_evidence(workspace_id,attempt_id,id),
 CHECK((state='complete' AND reason='' AND stored_bytes=original_bytes AND segment_count>0)
 OR (state='truncated' AND reason='METADATA_TRUNCATED' AND stored_bytes>0 AND stored_bytes<original_bytes AND segment_count>0)
 OR (state='too_large' AND reason='METADATA_TOO_LARGE' AND stored_bytes=0 AND segment_count=0)
 OR (state='capture_failed' AND reason IN ('PERSISTENCE_FAILED','ENCRYPTION_FAILED') AND stored_bytes=0 AND segment_count=0))
);
CREATE INDEX ai_captures_evidence ON ai_evidence_captures(workspace_id,attempt_id,evidence_id);
CREATE TABLE ai_evidence_objects (
 capture_id uuid NOT NULL REFERENCES ai_evidence_captures(id),
 number integer NOT NULL CHECK(number BETWEEN 1 AND 65536),
 plain_bytes integer NOT NULL CHECK(plain_bytes BETWEEN 1 AND 16384),
 nonce bytea NOT NULL CHECK(octet_length(nonce)=12),
 ciphertext bytea NOT NULL CHECK(octet_length(ciphertext)=plain_bytes+16),
 PRIMARY KEY(capture_id,number)
);
CREATE FUNCTION ai_check_capture_objects() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE c ai_evidence_captures; n bigint; total bigint; last_number integer; evidence ai_attempt_evidence;
BEGIN
 IF TG_TABLE_NAME='ai_evidence_captures' THEN
  SELECT * INTO c FROM ai_evidence_captures WHERE id=NEW.id;
 ELSE
  SELECT * INTO c FROM ai_evidence_captures WHERE id=NEW.capture_id;
 END IF;
 SELECT * INTO evidence FROM ai_attempt_evidence WHERE id=c.evidence_id;
 SELECT count(*),COALESCE(sum(plain_bytes),0),COALESCE(max(number),0) INTO n,total,last_number FROM ai_evidence_objects WHERE capture_id=c.id;
 IF n<>c.segment_count OR last_number<>n OR total<>c.stored_bytes OR evidence.metadata_bytes<>c.original_bytes OR evidence.digest<>c.digest THEN
  RAISE EXCEPTION 'AI_CAPTURE_OBJECT_MISMATCH' USING ERRCODE='23514';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER ai_capture_complete AFTER INSERT ON ai_evidence_captures DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ai_check_capture_objects();
CREATE CONSTRAINT TRIGGER ai_object_complete AFTER INSERT ON ai_evidence_objects DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ai_check_capture_objects();
CREATE TRIGGER ai_capture_immutable BEFORE UPDATE OR DELETE ON ai_evidence_captures FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_capture_no_truncate BEFORE TRUNCATE ON ai_evidence_captures FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_object_immutable BEFORE UPDATE OR DELETE ON ai_evidence_objects FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_object_no_truncate BEFORE TRUNCATE ON ai_evidence_objects FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
