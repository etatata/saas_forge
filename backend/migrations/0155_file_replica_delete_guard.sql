CREATE OR REPLACE FUNCTION preserve_ready_file_replica() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP = 'DELETE' OR NEW IS DISTINCT FROM OLD THEN
  RAISE EXCEPTION 'published file replica is immutable';
 END IF;
 RETURN NEW;
END
$$;

CREATE OR REPLACE TRIGGER immutable_file_replica
 BEFORE UPDATE OR DELETE ON file_replicas
 FOR EACH ROW EXECUTE FUNCTION preserve_ready_file_replica();
