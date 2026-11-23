-- Mutable directory placement belongs only to asset_organizations. Do not
-- infer a historical mapping from legacy file columns, even when values match.
-- A changed view owner may itself lack source privileges, preventing recursive
-- LOCK from reaching the metadata check. Report that case before locking too.
DO $$ BEGIN
 IF EXISTS (
  SELECT 1 FROM pg_class WHERE oid='filevault_versions'::regclass
   AND relowner<>(SELECT oid FROM pg_roles WHERE rolname=current_user)
 ) THEN
  RAISE EXCEPTION 'FILEVAULT_VIEW_METADATA_REVIEW_REQUIRED';
 END IF;
END $$;

-- Lock the view as well as its source before inspecting metadata and data.
LOCK TABLE filevault_versions, file_versions IN ACCESS EXCLUSIVE MODE;

-- Let the running PostgreSQL version canonicalize the known projection too;
-- deparser qualification and whitespace are not part of our schema contract.
CREATE TEMP VIEW pg_temp.filevault_versions_cleanup_expected AS
 SELECT DISTINCT id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at,
  folder_id,organization_revision
 FROM file_versions;

DO $$
BEGIN
 IF EXISTS (
  SELECT 1 FROM file_versions
  WHERE folder_id IS NOT NULL OR organization_revision <> 0
 ) THEN
  RAISE EXCEPTION 'FILE_VERSION_ORGANIZATION_MAPPING_REQUIRED';
 END IF;

 -- DROP/CREATE cannot retain arbitrary view privileges and behavior. Fail
 -- closed on custom metadata rather than silently replacing an access policy.
 IF EXISTS (
  SELECT 1 FROM pg_class c WHERE c.oid='filevault_versions'::regclass AND (
   c.relowner <> (SELECT oid FROM pg_roles WHERE rolname=current_user)
   OR c.relacl IS NOT NULL OR c.reloptions IS NOT NULL
   OR obj_description(c.oid,'pg_class') IS NOT NULL
   OR pg_get_viewdef(c.oid) <>
    pg_get_viewdef('pg_temp.filevault_versions_cleanup_expected'::regclass)
  )
 ) OR EXISTS (
  SELECT 1 FROM pg_attribute a
  WHERE a.attrelid='filevault_versions'::regclass AND a.attnum>0 AND NOT a.attisdropped
   AND (a.attacl IS NOT NULL OR a.attoptions IS NOT NULL
    OR col_description(a.attrelid,a.attnum) IS NOT NULL)
 ) OR EXISTS (
  SELECT 1 FROM pg_attrdef WHERE adrelid='filevault_versions'::regclass
 ) OR EXISTS (
  SELECT 1 FROM pg_rewrite WHERE ev_class='filevault_versions'::regclass AND rulename<>'_RETURN'
 ) OR EXISTS (
  SELECT 1 FROM pg_trigger WHERE tgrelid='filevault_versions'::regclass
 ) OR EXISTS (
  SELECT 1 FROM pg_seclabel WHERE classoid='pg_class'::regclass AND objoid='filevault_versions'::regclass
 ) OR EXISTS (
  -- Newly applied default grants could change access even if this view's
  -- current ACL is NULL. Both schema and global defaults affect creation.
  SELECT 1 FROM pg_default_acl d
  WHERE d.defaclrole=(SELECT oid FROM pg_roles WHERE rolname=current_user)
   AND d.defaclobjtype='r'
   AND d.defaclnamespace IN (0,current_schema()::regnamespace)
 ) THEN
  RAISE EXCEPTION 'FILEVAULT_VIEW_METADATA_REVIEW_REQUIRED';
 END IF;

END
$$;

-- Qualify both lifecycle statements so caller search_path cannot select a
-- similarly named persistent object and the ownership inventory sees removal.
DROP VIEW pg_temp.filevault_versions_cleanup_expected;

-- Canonicalize the original CHECK/default/index with this PostgreSQL version.
-- Object names alone cannot prove a dependency still has its 0024 definition.
CREATE TEMP TABLE pg_temp.file_version_directory_cleanup_expected (
 workspace_id uuid,
 folder_id uuid,
 organization_revision bigint NOT NULL DEFAULT 0 CHECK(organization_revision>=0)
);
CREATE INDEX file_version_directory_cleanup_expected_idx
 ON pg_temp.file_version_directory_cleanup_expected(workspace_id,folder_id);

DO $$
DECLARE
 workspace_column smallint;
 folder_column smallint;
 revision_column smallint;
 target_workspace_column smallint;
 target_id_column smallint;
 expected_check text;
 expected_default text;
 expected_index jsonb;
 expected_index_method oid;
BEGIN
 SELECT max(attnum) FILTER(WHERE attname='workspace_id'),
  max(attnum) FILTER(WHERE attname='folder_id'),
  max(attnum) FILTER(WHERE attname='organization_revision')
 INTO workspace_column,folder_column,revision_column
 FROM pg_attribute WHERE attrelid='file_versions'::regclass AND NOT attisdropped;
 SELECT max(attnum) FILTER(WHERE attname='workspace_id'),max(attnum) FILTER(WHERE attname='id')
 INTO target_workspace_column,target_id_column
 FROM pg_attribute WHERE attrelid='asset_folders'::regclass AND NOT attisdropped;
 SELECT pg_get_constraintdef(oid) INTO STRICT expected_check FROM pg_constraint
 WHERE conrelid='pg_temp.file_version_directory_cleanup_expected'::regclass AND contype='c';
 SELECT pg_get_expr(adbin,adrelid) INTO STRICT expected_default FROM pg_attrdef
 WHERE adrelid='pg_temp.file_version_directory_cleanup_expected'::regclass;
 SELECT to_jsonb(i)-'indexrelid'-'indrelid'-'indkey'-'indcheckxmin',c.relam
 INTO STRICT expected_index,expected_index_method
 FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid
 WHERE i.indexrelid='pg_temp.file_version_directory_cleanup_expected_idx'::regclass;

 -- PostgreSQL automatically drops a column's indexes and table constraints
 -- even without CASCADE. Accept only dependencies from the original schema.
 IF EXISTS (
  SELECT 1 FROM pg_depend d
  JOIN pg_attribute a ON a.attrelid=d.refobjid AND a.attnum=d.refobjsubid
  WHERE d.refclassid='pg_class'::regclass AND d.refobjid='file_versions'::regclass
   AND a.attname IN ('folder_id','organization_revision')
   AND NOT (
    (d.classid='pg_constraint'::regclass AND EXISTS (
     SELECT 1 FROM pg_constraint c WHERE c.oid=d.objid AND c.conrelid='file_versions'::regclass
      AND NOT c.condeferrable AND NOT c.condeferred AND c.convalidated
      AND c.conislocal AND c.coninhcount=0 AND c.conparentid=0
      AND (
       (c.conname='file_versions_organization_revision_check' AND c.contype='c'
        AND c.conkey=ARRAY[revision_column] AND NOT c.connoinherit
        AND pg_get_constraintdef(c.oid)=expected_check)
       OR
       (c.conname='file_versions_folder_fk' AND c.contype='f'
        AND c.conkey=ARRAY[workspace_column,folder_column]
        AND c.confrelid='asset_folders'::regclass
        AND c.confkey=ARRAY[target_workspace_column,target_id_column]
        AND c.confupdtype='a' AND c.confdeltype='a' AND c.confmatchtype='s')
      )
    )) OR
    (d.classid='pg_class'::regclass AND EXISTS (
     SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid
     WHERE i.indexrelid=d.objid AND i.indrelid='file_versions'::regclass
      AND c.relname='file_versions_folder_idx' AND c.relkind='i'
      AND c.relam=expected_index_method AND c.reloptions IS NULL
      AND c.reltablespace=0 AND obj_description(c.oid,'pg_class') IS NULL
      AND i.indkey[0]=workspace_column AND i.indkey[1]=folder_column
      -- Includes key/total counts, uniqueness, method options, operator classes,
      -- collation, expressions and predicates; only identities/HOT bookkeeping
      -- and the separately verified source attribute numbers may differ.
      AND (to_jsonb(i)-'indexrelid'-'indrelid'-'indkey'-'indcheckxmin')=expected_index
    )) OR
    (d.classid='pg_attrdef'::regclass AND EXISTS (
     SELECT 1 FROM pg_attrdef f WHERE f.oid=d.objid AND f.adrelid=a.attrelid AND f.adnum=a.attnum
      AND f.adnum=revision_column AND pg_get_expr(f.adbin,f.adrelid)=expected_default
    )) OR
    (d.classid='pg_rewrite'::regclass AND EXISTS (
     SELECT 1 FROM pg_rewrite r WHERE r.oid=d.objid
      AND r.ev_class='filevault_versions'::regclass AND r.rulename='_RETURN'
    ))
   )
 ) THEN
  RAISE EXCEPTION 'FILE_VERSION_ORGANIZATION_DEPENDENCY_REVIEW_REQUIRED';
 END IF;
END
$$;

DROP TABLE pg_temp.file_version_directory_cleanup_expected;

-- No CASCADE: unregistered consumers must remain intact when upgrade fails.
DROP VIEW filevault_versions;
ALTER TABLE file_versions DROP COLUMN folder_id, DROP COLUMN organization_revision;
CREATE VIEW filevault_versions AS
 SELECT DISTINCT id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at
 FROM file_versions;
