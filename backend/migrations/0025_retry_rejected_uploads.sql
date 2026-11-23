CREATE OR REPLACE FUNCTION preserve_ready_file_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.state = 'ready' AND NEW IS DISTINCT FROM OLD THEN
  RAISE EXCEPTION 'published file version is immutable';
 END IF;
 RETURN NEW;
END
$$;
