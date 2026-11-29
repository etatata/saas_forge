# Spec Delta

## Purpose

统一 SaaSForge 的用户身份、会话、资料和历史数据入口，消除运行时 merchant 身份域。

## ADDED Requirements

### Requirement: User identity domain

系统 SHALL 使用 `user` 作为普通用户身份域，Admin 继续使用独立的 `admin` 身份域。

#### Scenario: User login

- **WHEN** 用户通过密码、魔法链接或 OAuth 登录
- **THEN** 系统创建 canonical `users` 和 `sessions` 关联的用户会话，并返回 `identityDomain: user`

#### Scenario: User session cannot enter admin

- **WHEN** user session 请求 Admin 页面或 Admin API
- **THEN** 系统拒绝请求，不授予 Admin 权限

### Requirement: Canonical user profile

用户资料、资料修订号和头像版本 SHALL 存储在 canonical user 表和 user avatar 表中。

#### Scenario: Profile migration

- **WHEN** legacy conversion 已完成且执行用户域迁移
- **THEN** 可映射资料、头像元数据、workspace 成员和审计关联进入 canonical 表

#### Scenario: Legacy session invalidation

- **WHEN** 用户域迁移完成
- **THEN** merchant session、challenge 和旧 CSRF 凭证全部失效，用户通过 user 入口重新登录

### Requirement: User contract names

公开用户契约 SHALL 使用 UserSession、User* 类型和 user operation ID，不发布 merchant 身份名称。

#### Scenario: Generated contract

- **WHEN** 运行契约 bundle 和 TypeScript client 生成
- **THEN** 生成物只包含 user 身份名称和 user Admin 路径
