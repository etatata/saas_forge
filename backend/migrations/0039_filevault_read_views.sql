-- 文件元数据只有 filevault 写入；领域目录通过不可自动更新的视图读取。
CREATE VIEW filevault_files AS SELECT DISTINCT * FROM files;
CREATE VIEW filevault_versions AS SELECT DISTINCT * FROM file_versions;
CREATE VIEW filevault_uploads AS
 SELECT DISTINCT id,workspace_id,file_id,version_id,user_id,created_at,state,content_type
 FROM upload_sessions;
CREATE VIEW filevault_replicas AS SELECT DISTINCT * FROM file_replicas;
CREATE VIEW filevault_platform_files AS SELECT DISTINCT * FROM system_asset_files;
