ALTER TABLE ai_attempts ADD CONSTRAINT ai_attempt_usage_source UNIQUE(workspace_id,id,capability_code);
CREATE TABLE ai_native_usage (
 workspace_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 capability_code text NOT NULL,
 input_tokens bigint NOT NULL,
 output_tokens bigint NOT NULL,
 image_count bigint NOT NULL,
 video_seconds bigint NOT NULL,
 video_count bigint NOT NULL,
 resolution_tier bigint NOT NULL,
 observed_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,attempt_id),
 FOREIGN KEY(workspace_id,attempt_id,capability_code) REFERENCES ai_attempts(workspace_id,id,capability_code),
 CHECK((capability_code='script.generate' AND input_tokens BETWEEN 1 AND 128000 AND output_tokens BETWEEN 1 AND 16384 AND image_count=0 AND video_seconds=0 AND video_count=0 AND resolution_tier=0) OR
       (capability_code='image.generate' AND input_tokens=0 AND output_tokens=0 AND image_count=1 AND video_seconds=0 AND video_count=0 AND resolution_tier=0) OR
       (capability_code='video.image_to_video' AND input_tokens=0 AND output_tokens=0 AND image_count=0 AND video_seconds BETWEEN 2 AND 15 AND video_count=1 AND resolution_tier IN (720,1080)))
);
CREATE TRIGGER ai_native_usage_immutable BEFORE UPDATE OR DELETE ON ai_native_usage FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_native_usage_no_truncate BEFORE TRUNCATE ON ai_native_usage FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
