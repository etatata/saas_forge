# Spec Delta

## Purpose

保留 Admin 用户和 workspace 管理能力，同时把权限、路径、类型和审计语义统一为 user。

## ADDED Requirements

### Requirement: User administration

Admin 用户管理 SHALL 使用 `user.read` 和 `user.manage` 权限以及 `/admin/users` 路径。

#### Scenario: Read users

- **WHEN** 具有 `user.read` 的 Admin 查询用户
- **THEN** 系统返回脱敏邮箱、workspace 成员关系、邀请记录和最近登录记录

#### Scenario: Disable user

- **WHEN** 具有 `user.manage` 且完成 MFA 重新验证的 Admin 停用用户
- **THEN** 系统提升用户安全版本、撤销用户会话、保留 workspace 数据并写入 user 审计记录

### Requirement: Workspace administration

Admin workspace 查询、限制和解除限制 SHALL 保持原有权限校验、事务锁和审计行为，并使用 user 语义描述。

#### Scenario: Restrict workspace

- **WHEN** 具有 `user.manage` 的 Admin 完成 MFA 重新验证并限制 workspace
- **THEN** 系统在同一事务写入限制状态和 user 审计记录，并阻止新的付费或生成动作
