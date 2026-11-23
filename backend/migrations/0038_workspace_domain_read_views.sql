-- 仅暴露空间领域需要的账号展示信息；DISTINCT 使这些视图不可自动更新。
CREATE VIEW identity_workspace_accounts AS
 SELECT DISTINCT id,email,nickname,status,email_verified_at,default_workspace_id
 FROM merchant_users;
CREATE VIEW identity_workspace_admins AS
 SELECT DISTINCT id,email FROM admin_users;
-- 账号管理只读空间摘要；空间状态及成员关系仍由 workspace 唯一写入。
CREATE VIEW workspace_membership_directory AS
 SELECT DISTINCT m.user_id,m.workspace_id,w.name AS workspace_name,m.role,m.created_at,
 w.restricted_at IS NOT NULL AS restricted
 FROM workspace_memberships m JOIN workspaces w ON w.id=m.workspace_id;
CREATE VIEW workspace_public_spaces AS
 SELECT DISTINCT id,name FROM workspaces;

-- workspace 唯一维护空间邀请生命周期；identity 维护 bootstrap 注册与邮件投递事实。
-- 视图的 CHECK OPTION 阻止空间领域写入 bootstrap 记录。
CREATE VIEW workspace_invitations AS
 SELECT * FROM registration_invitations WHERE invitation_kind='workspace'
 WITH CASCADED CHECK OPTION;
